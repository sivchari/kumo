package autoscaling

import (
	"cmp"
	"slices"
	"strings"
	"time"
)

// waitingProtected is the status reason while only protected instances are left
// to replace.
const waitingProtected = "Waiting for instances protected from scale in to lose their protection."

// outdated reports whether the refresh still has to replace the instance.
func (f *instanceRefresh) outdated(inst *instance) bool {
	// An instance yet to be launched takes the configuration of that moment.
	if (inst.ID == "" && !inst.busy) || (inst.Protected && f.Preferences.ScaleInProtectedInstances == choiceIgnore) {
		return false
	}

	return inst.Generation < f.Generation
}

// stale reports whether the instance is one a refresh under way is replacing.
func (r *groupRecord) stale(inst *instance) bool {
	refresh := r.activeRefresh()

	return refresh != nil && refresh.Status != refreshCancelling && refresh.outdated(inst)
}

// releaseAhead counts the replacements launched ahead like any instance, so
// that scaling in removes what is then too many.
func releaseAhead(r *groupRecord) {
	for _, inst := range r.Instances {
		inst.Ahead = false
	}
}

// ready reports whether the instance is in service, healthy and, if it is new,
// warmed up.
func (m *MemoryStorage) ready(r *groupRecord, refresh *instanceRefresh, inst *instance) bool {
	if inst.Phase != phaseInService || inst.HealthStatus != healthHealthy {
		return false
	}

	warmup := time.Duration(*refresh.Preferences.InstanceWarmup) * time.Second

	return inst.Generation < r.Generation || !m.now().Before(inst.InServiceAt.Add(warmup))
}

// warming reports how many replacements have yet to be ready.
func (m *MemoryStorage) warming(r *groupRecord, refresh *instanceRefresh) int {
	return r.count(func(i *instance) bool {
		return i.counted() && i.Generation == r.Generation && !m.ready(r, refresh, i)
	})
}

// progressLocked returns how much of the refresh is done, in percent, and how
// many instances it has yet to replace.
func (m *MemoryStorage) progressLocked(r *groupRecord, refresh *instanceRefresh) (percentage, remaining int) {
	remaining = r.count(func(i *instance) bool { return i.counted() && refresh.outdated(i) })

	if refresh.Total == 0 {
		return percent, remaining
	}

	// An instance is done once its replacement is ready.
	replaced := r.count(func(i *instance) bool { return i.counted() && i.Generation == r.Generation && m.ready(r, refresh, i) })
	done := min(replaced, max(refresh.Total-remaining, 0))

	return done * percent / refresh.Total, remaining
}

// replacementBounds returns how many instances a refresh may have out of
// service below the desired capacity, and how many it may launch above it.
func replacementBounds(refresh *instanceRefresh, desired int) (remove, add int) {
	high := percent
	if p := refresh.Preferences.MaxHealthyPercentage; p != nil {
		high = *p
	}

	remove = desired - (desired**refresh.Preferences.MinHealthyPercentage+percent-1)/percent
	add = desired*high/percent - desired

	// A group too small for its percentages replaces one instance at a time:
	// ahead if the maximum was asked for, or else by terminating first.
	switch {
	case remove > 0 || add > 0:
	case refresh.Preferences.MaxHealthyPercentage != nil:
		add = 1
	default:
		remove = 1
	}

	return remove, add
}

// refreshLocked takes the refresh of the group one step on.
func (m *MemoryStorage) refreshLocked(r *groupRecord) bool {
	refresh := r.activeRefresh()

	switch {
	case refresh == nil:
		return false
	// Cancelling does not replace anything, so it ends even when suspended.
	case refresh.Status == refreshCancelling:
		return m.finishCancelLocked(r, refresh)
	case r.suspended(processInstanceRefresh):
		return false
	case refresh.Status == refreshPending:
		refresh.Status = refreshInProgress

		return true
	case m.completeRefreshLocked(r, refresh):
		return true
	case r.suspended(processLaunch) || r.suspended(processTerminate) || r.failed&(launchForCapacity|launchForRefresh) != 0:
		return false
	default:
		return m.terminateOutdatedLocked(r, refresh) || m.launchAheadLocked(r, refresh)
	}
}

// finishCancelLocked ends a cancelled refresh once nothing is in flight.
func (m *MemoryStorage) finishCancelLocked(r *groupRecord, refresh *instanceRefresh) bool {
	if slices.ContainsFunc(r.Instances, func(i *instance) bool {
		return i.busy || i.leaving() || strings.HasPrefix(i.Phase, phasePending)
	}) {
		return false
	}

	m.finishRefreshLocked(r, refresh, refreshCancelled)

	return true
}

// completeRefreshLocked ends a refresh that has replaced everything, after
// taking the outdated instances of the warm pool out.
func (m *MemoryStorage) completeRefreshLocked(r *groupRecord, refresh *instanceRefresh) bool {
	outstanding := slices.ContainsFunc(r.Instances, func(i *instance) bool { return !i.Warm && refresh.outdated(i) })
	if outstanding || m.warming(r, refresh) > 0 || r.count((*instance).counted) < r.Group.DesiredCapacity {
		return false
	}

	retired := false

	for _, inst := range r.Instances {
		if inst.pooled() && !inst.busy && inst.ID != "" && refresh.outdated(inst) {
			m.beginTerminationLocked(r, inst, m.becausef("an instance was taken out of the warm pool for an instance refresh"))

			retired = true
		}
	}

	if retired || slices.ContainsFunc(r.Instances, refresh.outdated) {
		return retired
	}

	if refresh.Target != nil {
		useTarget(&r.Group, refresh.Target)
	}

	m.finishRefreshLocked(r, refresh, refreshSuccessful)

	return true
}

// finishRefreshLocked ends the refresh with the status, keeping its progress.
func (m *MemoryStorage) finishRefreshLocked(r *groupRecord, refresh *instanceRefresh, status string) {
	refresh.PercentageComplete, refresh.InstancesToUpdate = m.progressLocked(r, refresh)

	if status == refreshSuccessful {
		refresh.PercentageComplete, refresh.InstancesToUpdate, refresh.StatusReason = percent, 0, ""
	}

	now := m.now()
	refresh.Status, refresh.EndTime = status, &now

	releaseAhead(r)
}

// replaceable lists the instances the refresh can replace now, the oldest
// record first. Protected ones are left to wait for, unless it replaces them.
func replaceable(r *groupRecord, refresh *instanceRefresh) (ready []*instance, protected int) {
	for _, inst := range r.Instances {
		switch {
		case !inst.counted() || inst.busy || inst.ID == "" || !refresh.outdated(inst):
		case inst.Protected && refresh.Preferences.ScaleInProtectedInstances == choiceWait:
			protected++
		default:
			ready = append(ready, inst)
		}
	}

	slices.SortFunc(ready, func(a, b *instance) int { return cmp.Compare(a.Key, b.Key) })

	return ready, protected
}

// terminateOutdatedLocked takes one outdated instance out of service, if enough
// healthy ones stay and the max size leaves room for those still leaving.
func (m *MemoryStorage) terminateOutdatedLocked(r *groupRecord, refresh *instanceRefresh) bool {
	candidates, protected := replaceable(r, refresh)

	refresh.StatusReason = ""
	if len(candidates) == 0 && protected > 0 {
		refresh.StatusReason = waitingProtected
	}

	// A replacement launched ahead takes the place of the victim; without one
	// another launches while the victim still leaves, which takes room.
	ahead := slices.IndexFunc(r.Instances, func(i *instance) bool { return i.Ahead && i.counted() })
	if len(candidates) == 0 || (ahead < 0 && !roomToReplace(r)) {
		return false
	}

	// One that serves nobody goes first, or else one of the fullest zone.
	idle := filterInstances(candidates, func(i *instance) bool { return !m.ready(r, refresh, i) })
	if len(idle) == 0 {
		idle = zoneCandidates(r, candidates)
	}

	victim := idle[0]

	healthy := r.count(func(i *instance) bool { return i.counted() && m.ready(r, refresh, i) })
	if m.ready(r, refresh, victim) {
		healthy--
	}

	if remove, _ := replacementBounds(refresh, r.Group.DesiredCapacity); healthy < r.Group.DesiredCapacity-remove {
		return false
	}

	m.beginTerminationLocked(r, victim, m.becausef("an instance was taken out of service for an instance refresh"))

	if ahead >= 0 {
		r.Instances[ahead].Ahead = false
	}

	return true
}

// launchAheadLocked launches a replacement before the instance it replaces
// leaves, in the zone of that instance.
func (m *MemoryStorage) launchAheadLocked(r *groupRecord, refresh *instanceRefresh) bool {
	ahead := r.count(func(i *instance) bool { return i.Ahead && i.counted() })
	candidates, _ := replaceable(r, refresh)

	_, add := replacementBounds(refresh, r.Group.DesiredCapacity)
	if ahead >= add || len(candidates) <= ahead || !roomToReplace(r) ||
		r.count((*instance).counted)-ahead != r.Group.DesiredCapacity {
		return false
	}

	zones := leastUsedZones(r, false)
	if i := slices.Index(zones, candidates[ahead].AvailabilityZone); i > 0 {
		zones = slices.Insert(slices.Delete(zones, i, i+1), 0, candidates[ahead].AvailabilityZone)
	}

	m.launchLocked(r, false, zones, m.becausef("an instance was launched to replace another for an instance refresh")).Ahead = true

	return true
}
