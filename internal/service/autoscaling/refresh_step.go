package autoscaling

import (
	"cmp"
	"slices"
	"time"
)

const (
	// refreshTimeout is how long replacements may make no progress before the
	// refresh fails.
	refreshTimeout = time.Hour
	// waitingProtected is the status reason while only protected instances are
	// left to replace.
	waitingProtected = "Waiting for instances protected from scale in to lose their protection."
	// waitingUnhealthy is the status reason while an unhealthy replacement is
	// not replaced.
	waitingUnhealthy = "Waiting for the ReplaceUnhealthy process to replace an unhealthy instance."
)

// outdated reports whether the refresh still has to replace the instance. A
// rollback replaces what the refresh launched.
func (f *instanceRefresh) outdated(inst *instance) bool {
	// An instance yet to be launched takes the configuration of that moment.
	if (inst.ID == "" && !inst.busy) || (inst.Protected && f.Preferences.ScaleInProtectedInstances == choiceIgnore) {
		return false
	}

	if f.RollbackDetails != nil {
		return inst.Generation == f.Generation
	}

	return inst.Generation < f.Generation && !inst.Kept
}

// stale reports whether the instance is one a refresh under way is replacing.
func (r *groupRecord) stale(inst *instance) bool {
	refresh := r.activeRefresh()

	return refresh != nil && refresh.Status != refreshCancelling && refresh.outdated(inst)
}

// aheadOf reports whether the instance is a replacement launched ahead that is
// still in the group.
func aheadOf(inst *instance) bool {
	return inst.Ahead && inst.counted()
}

// countAhead counts one replacement launched ahead toward the desired
// capacity, and reports whether there was one.
func countAhead(r *groupRecord) bool {
	i := slices.IndexFunc(r.Instances, aheadOf)
	if i < 0 {
		return false
	}

	r.Instances[i].Ahead = false

	return true
}

// releaseAheadLocked gives up the replacements launched ahead beyond the first
// keep, those not serving first, and reports whether there was one. One that is
// not ready yet leaves if the group holds its desired capacity without it in
// instances no worse than it. The others count like any instance, so that
// scaling in removes what is then too many.
func (m *MemoryStorage) releaseAheadLocked(r *groupRecord, refresh *instanceRefresh, keep int) bool {
	ahead := filterInstances(r.Instances, aheadOf)
	if len(ahead) <= keep {
		return false
	}

	slices.SortStableFunc(ahead, servingFirst)

	r.IdleFirst = true

	for _, inst := range ahead[keep:] {
		held := r.count(func(i *instance) bool { return i.counted() && !i.Ahead && (!inst.serving() || i.serving()) })
		inst.Ahead = false

		switch {
		case m.ready(r, refresh, inst) || held < r.Group.DesiredCapacity || r.suspended(processTerminate):
		case inst.ID == "":
			// The launch in progress reports back to nothing and is terminated.
			m.endActivityLocked(r, inst, activityCancelled, "")
			r.remove(inst)
		default:
			m.beginTerminationLocked(r, inst, m.becausef("a replacement that is not needed anymore was taken out of service"))
		}
	}

	return true
}

// stillToReplace counts the instances a replacement launched ahead can still
// take the place of.
func stillToReplace(r *groupRecord, refresh *instanceRefresh) int {
	wait := refresh.Preferences.ScaleInProtectedInstances == choiceWait

	return r.count(func(i *instance) bool {
		return i.counted() && !i.Ahead && refresh.outdated(i) && (!wait || !i.Protected)
	})
}

// aheadToKeep is how many replacements launched ahead the refresh holds on to:
// one for each instance they can still take the place of, within the healthy
// maximum of the desired capacity, which may have shrunk since they launched.
func aheadToKeep(r *groupRecord, refresh *instanceRefresh) int {
	_, add := replacementBounds(refresh, r.Group.DesiredCapacity)

	return min(stillToReplace(r, refresh), add)
}

// serving reports whether the instance is in service and healthy.
func (i *instance) serving() bool {
	return i.Phase == phaseInService && i.HealthStatus == healthHealthy
}

// servingFirst orders the instances that serve before the others.
func servingFirst(a, b *instance) int {
	switch {
	case a.serving() == b.serving():
		return 0
	case a.serving():
		return -1
	default:
		return 1
	}
}

// stallLocked records that a replacement of the refresh under way, if any,
// failed. An instance of the warm pool is not a replacement.
//
// The refresh times out on a failure, not by the clock alone: a replacement
// that is launching, waiting on a hook or warming up may still succeed. Those
// launched after the failed one do not count, as they may be its retries.
func (m *MemoryStorage) stallLocked(r *groupRecord, reason string, failed *instance) {
	refresh := r.activeRefresh()
	if refresh == nil || failed.Warm || failed.Generation != r.Generation {
		return
	}

	// What got ready before this failure was progress.
	m.noteProgressLocked(r, refresh)

	refresh.StatusReason = reason

	switch {
	case refresh.StalledSince == nil:
		now := m.now()
		refresh.StalledSince = &now
	case m.now().Sub(*refresh.StalledSince) >= refreshTimeout:
		// A later failure of the same pass, such as that of the retry, does
		// not undo the verdict.
		refresh.TimedOut = refresh.TimedOut || !slices.ContainsFunc(r.Instances, func(i *instance) bool {
			return i.Key < failed.Key && i.counted() && i.Generation == r.Generation &&
				i.HealthStatus == healthHealthy && !m.ready(r, refresh, i)
		})
	}
}

// noteProgressLocked restarts the clock of a refresh if a replacement got ready
// since one failed.
func (m *MemoryStorage) noteProgressLocked(r *groupRecord, refresh *instanceRefresh) {
	since := refresh.StalledSince
	if since == nil {
		return
	}

	warmup := time.Duration(*refresh.Preferences.InstanceWarmup) * time.Second

	if slices.ContainsFunc(r.Instances, func(i *instance) bool {
		return i.counted() && i.Generation == r.Generation && m.ready(r, refresh, i) && i.InServiceAt.Add(warmup).After(*since)
	}) {
		refresh.StatusReason = ""
		refresh.restartClock()
	}
}

// awaitProtectedLocked tracks since when only instances protected from scale in
// are left to replace, with nothing else on its way.
func (m *MemoryStorage) awaitProtectedLocked(r *groupRecord, refresh *instanceRefresh) {
	candidates, protected := replaceable(r, refresh)
	if len(candidates) > 0 || protected == 0 {
		if refresh.StatusReason == waitingProtected {
			refresh.StatusReason = ""
		}

		refresh.ProtectedSince = nil

		return
	}

	refresh.StatusReason = waitingProtected

	switch {
	case m.warming(r, refresh) > 0 || r.count((*instance).counted) < r.Group.DesiredCapacity:
		refresh.ProtectedSince = nil
	case refresh.ProtectedSince == nil:
		now := m.now()
		refresh.ProtectedSince = &now
	}
}

// noteUnhealthyLocked says why a refresh waits while nothing replaces one of
// its unhealthy instances.
func noteUnhealthyLocked(r *groupRecord, refresh *instanceRefresh) {
	stuck := r.suspended(processReplaceUnhealthy) && slices.ContainsFunc(r.Instances, func(i *instance) bool {
		return i.counted() && i.Generation == r.Generation && i.HealthStatus == healthUnhealthy
	})

	switch {
	case stuck:
		refresh.StatusReason = waitingUnhealthy
	case refresh.StatusReason == waitingUnhealthy:
		refresh.StatusReason = ""
	}
}

// ready reports whether the instance serves and, if it is new, has warmed up.
func (m *MemoryStorage) ready(r *groupRecord, refresh *instanceRefresh, inst *instance) bool {
	if !inst.serving() {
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

// replacements counts the replacements that are ready. Instances above the
// capacity the refresh started with replace nothing.
func (m *MemoryStorage) replacements(r *groupRecord, refresh *instanceRefresh) int {
	ready := r.count(func(i *instance) bool {
		return i.counted() && i.Generation == r.Generation && m.ready(r, refresh, i)
	})

	return max(ready-max(r.Group.DesiredCapacity-refresh.Desired, 0), 0)
}

// pauseClock restarts the clock of a refresh while a process it needs is
// suspended, so that the hour does not run while it is paused.
func pauseClock(r *groupRecord, refresh *instanceRefresh) {
	if refresh == nil {
		return
	}

	if r.suspended(processInstanceRefresh) || r.suspended(processLaunch) || r.suspended(processTerminate) {
		refresh.restartClock()
	}
}

// stalledOutLocked reports whether the refresh has gone refreshTimeout without
// progress.
func (m *MemoryStorage) stalledOutLocked(r *groupRecord, refresh *instanceRefresh) bool {
	m.noteProgressLocked(r, refresh)
	m.awaitProtectedLocked(r, refresh)

	return refresh.TimedOut || refresh.ProtectedSince != nil && m.now().Sub(*refresh.ProtectedSince) >= refreshTimeout
}

// progressLocked returns how much of the refresh is done, in percent, and how
// many instances it has yet to replace. It records the percentage, which never
// goes back in a rollout, as a scale-out or an attach does not undo what was
// replaced, and never goes up in a rollback.
//
// In a rollback the percentage is that of the instances still to roll back, and
// InstancesToUpdate stays at the instances the refresh had not updated, which
// the rollback leaves alone.
func (m *MemoryStorage) progressLocked(r *groupRecord, refresh *instanceRefresh) (percentage, remaining int) {
	remaining = r.count(func(i *instance) bool { return i.counted() && refresh.outdated(i) })

	switch {
	case refresh.RollbackDetails != nil:
		// A refresh that began with nothing to replace stays at 0 percent.
		refresh.PercentageComplete = min(refresh.PercentageComplete, remaining*percent/max(refresh.Total, 1))

		return refresh.PercentageComplete, refresh.RollbackDetails.InstancesToUpdateOnRollback
	// With nothing to replace there is no progress until the refresh succeeds.
	case refresh.Total == 0:
		return 0, remaining
	default:
		// An instance is done once its replacement is ready.
		done := min(m.replacements(r, refresh), max(refresh.Total-remaining, 0))
		refresh.PercentageComplete = max(refresh.PercentageComplete, done*percent/refresh.Total)

		return refresh.PercentageComplete, remaining
	}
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
	pauseClock(r, refresh)

	switch {
	case refresh == nil:
		return false
	// Cancelling does not replace anything, so it ends even when suspended.
	case refresh.Status == refreshCancelling:
		return m.finishCancelLocked(r, refresh)
	// Nor does giving up a replacement with nothing left to replace.
	case m.releaseAheadLocked(r, refresh, aheadToKeep(r, refresh)):
		return true
	case r.suspended(processInstanceRefresh):
		return false
	case refresh.Status == refreshPending:
		refresh.Status = refreshInProgress

		return true
	case m.completeRefreshLocked(r, refresh):
		return true
	}

	// Record the progress reached before the group changes under it.
	m.progressLocked(r, refresh)
	noteUnhealthyLocked(r, refresh)

	switch {
	case r.suspended(processLaunch) || r.suspended(processTerminate):
		return false
	case m.stalledOutLocked(r, refresh):
		m.failRefreshLocked(r, refresh)

		return true
	case r.waiting(launchForCapacity|launchForRefresh, m.now()):
		return false
	default:
		return m.terminateOutdatedLocked(r, refresh) || m.launchAheadLocked(r, refresh)
	}
}

// finishCancelLocked ends a cancelled refresh once what was in flight in the
// group at the cancel is done, whatever its warm pool is doing. What starts
// afterwards is not waited for, as launches that keep failing would otherwise
// never let the refresh end.
func (m *MemoryStorage) finishCancelLocked(r *groupRecord, refresh *instanceRefresh) bool {
	if slices.ContainsFunc(r.Instances, func(i *instance) bool { return i.InFlight }) {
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

	if refresh.Status == refreshRollbackInProgress {
		m.finishRefreshLocked(r, refresh, refreshRollbackSuccessful)

		return true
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

	switch status {
	case refreshSuccessful:
		refresh.PercentageComplete, refresh.InstancesToUpdate, refresh.StatusReason = percent, 0, ""
	case refreshRollbackSuccessful:
		refresh.PercentageComplete, refresh.StatusReason = 0, ""
	}

	now := m.now()
	refresh.Status, refresh.EndTime = status, &now
	refresh.restartClock()

	m.releaseAheadLocked(r, refresh, 0)
}

// failRefreshLocked gives up on a refresh that stalled, rolling it back if it
// was asked to.
func (m *MemoryStorage) failRefreshLocked(r *groupRecord, refresh *instanceRefresh) {
	switch {
	case refresh.Status == refreshRollbackInProgress:
		m.finishRefreshLocked(r, refresh, refreshRollbackFailed)
	case !*refresh.Preferences.AutoRollback:
		m.finishRefreshLocked(r, refresh, refreshFailed)
	default:
		m.startRollbackLocked(r, refresh, refresh.StatusReason)
	}
}

// startRollbackLocked turns a refresh under way into replacing what it launched
// with the configuration the group had.
func (m *MemoryStorage) startRollbackLocked(r *groupRecord, refresh *instanceRefresh, reason string) {
	percentage, remaining := m.progressLocked(r, refresh)
	refresh.RollbackDetails = &RollbackDetails{
		RollbackReason:               reason,
		RollbackStartTime:            m.now(),
		PercentageCompleteOnRollback: percentage,
		InstancesToUpdateOnRollback:  remaining,
	}
	refresh.Status, refresh.StatusReason = refreshRollbackInProgress, ""
	refresh.restartClock()

	m.releaseAheadLocked(r, refresh, 0)

	// Instances launched from here on are not those the rollback replaces.
	r.Generation++
	// What it launches now may well succeed.
	r.backoff = nil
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
// healthy ones stay.
func (m *MemoryStorage) terminateOutdatedLocked(r *groupRecord, refresh *instanceRefresh) bool {
	candidates, _ := replaceable(r, refresh)
	if len(candidates) == 0 {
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
	// A replacement launched ahead takes the place of the victim, or else one
	// is owed.
	victim.Owed = !countAhead(r)

	return true
}

// launchAheadLocked launches a replacement before the instance it replaces
// leaves, in the zone of that instance.
func (m *MemoryStorage) launchAheadLocked(r *groupRecord, refresh *instanceRefresh) bool {
	ahead := r.count(aheadOf)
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
