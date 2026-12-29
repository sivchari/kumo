package autoscaling

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"time"
)

// groupNameTag is the tag EC2 instances of a group carry.
const groupNameTag = "aws:autoscaling:groupName"

// rebalanceSpread is the difference in instances between two zones that calls
// for rebalancing.
const rebalanceSpread = 2

// rebalanceMarginDivisor gives the 10 percent of the max size a rebalance may
// exceed it by.
const rebalanceMarginDivisor = 10

// becausef words the cause of an activity, as of now.
func (m *MemoryStorage) becausef(format string, args ...any) string {
	return "At " + m.now().Format(time.RFC3339) + " " + fmt.Sprintf(format, args...) + "."
}

// capacityCauseLocked returns the cause of the capacity change in progress:
// the request that asked for it, or else the difference described. Every
// activity of one change answers the same.
func (m *MemoryStorage) capacityCauseLocked(r *groupRecord, format string, args ...any) string {
	if r.Cause == "" {
		r.Cause = m.becausef(format, args...)
	}

	return r.Cause
}

// replaceLocked takes one unhealthy or expired instance out of service. Scale-in
// protection does not keep an unhealthy instance from being replaced.
func (m *MemoryStorage) replaceLocked(r *groupRecord) bool {
	if r.suspended(processReplaceUnhealthy) || r.suspended(processTerminate) {
		return false
	}

	for _, inst := range r.Instances {
		if inst.busy || inst.ID == "" || inst.leaving() {
			continue
		}

		switch {
		case inst.HealthStatus == healthUnhealthy:
			m.stallLocked(r, "A replacement instance was unhealthy.", inst)

			cause := inst.UnhealthyCause
			if cause == "" {
				cause = m.becausef("an instance was taken out of service in response to an unhealthy health status")
			}

			m.beginTerminationLocked(r, inst, cause)
		case m.expired(r, inst):
			m.beginTerminationLocked(r, inst, m.becausef("an instance was taken out of service because it reached the maximum instance lifetime"))
		default:
			continue
		}

		return true
	}

	return false
}

// expired reports whether the instance is to be replaced for its age. A
// protected one is not, and none is while its replacement cannot be launched.
func (m *MemoryStorage) expired(r *groupRecord, inst *instance) bool {
	lifetime := r.Group.MaxInstanceLifetime

	return lifetime != nil && inst.Phase == phaseInService && !inst.Protected && !r.suspended(processLaunch) &&
		m.now().Sub(inst.LaunchedAt) >= time.Duration(*lifetime)*time.Second
}

// scaleLocked takes one instance into or out of service to meet the desired
// capacity.
func (m *MemoryStorage) scaleLocked(r *groupRecord) bool {
	current := r.count(func(i *instance) bool { return i.counted() && !i.Ahead })

	switch desired := r.Group.DesiredCapacity; {
	// A replacement launched ahead takes the place of an instance that left
	// before the refresh took it out.
	case current < desired && countAhead(r):
		return true
	case current < desired && !r.suspended(processLaunch) && !r.waiting(launchForCapacity, m.now()):
		return m.fillCapacityLocked(r, current, desired)
	case current > desired && !r.suspended(processTerminate):
		return m.scaleInLocked(r, current, desired)
	default:
		// The change a request asked for is done; what comes next has its
		// own cause.
		if current == desired {
			r.Cause, r.IdleFirst = "", false
		}

		return false
	}
}

// fillCapacityLocked adds one instance the group is short of, if it may now. A
// refresh takes instances out first, so the replacements it owes wait while
// those still leaving fill the margin above the max size. Nothing else does.
func (m *MemoryStorage) fillCapacityLocked(r *groupRecord, current, desired int) bool {
	owed := filterInstances(r.Instances, func(i *instance) bool { return i.Owed && i.leaving() })
	if r.activeRefresh() != nil && desired-current <= len(owed) {
		if !roomToReplace(r) {
			return false
		}

		owed[0].Owed = false
	}

	m.scaleOutLocked(r, current, desired)

	return true
}

// scaleOutLocked adds one instance, preferring one of the warm pool.
func (m *MemoryStorage) scaleOutLocked(r *groupRecord, current, desired int) {
	cause := m.capacityCauseLocked(r, "an instance was started in response to a difference between desired and actual capacity, increasing the capacity from %d to %d", current, desired)

	for _, inst := range r.Instances {
		if inst.Warm && !inst.busy && inst.HealthStatus == healthHealthy && (inst.Phase == phaseStopped || inst.Phase == phaseRunning) && !r.stale(inst) {
			inst.Warm = false
			inst.setPhase(phasePending)
			m.startActivityLocked(r, inst, describeLaunch+" from the warm pool", cause)

			return
		}
	}

	m.launchLocked(r, false, leastUsedZones(r, false), cause)
}

// launchLocked records an instance to launch in one of the zones.
func (m *MemoryStorage) launchLocked(r *groupRecord, warm bool, zones []string, cause string) *instance {
	m.LastKey++
	inst := &instance{
		Key:          m.LastKey,
		Warm:         warm,
		Phase:        phasePending,
		HealthStatus: healthHealthy,
		Protected:    r.Group.NewInstancesProtectedFromScaleIn,
		Zones:        zones,
		Spot:         !warm && nextIsSpot(r),
		Generation:   r.Generation,
	}

	if len(zones) > 0 {
		inst.AvailabilityZone = zones[0]
	}

	r.Instances = append(r.Instances, inst)

	description := describeLaunch
	if warm {
		description = describeWarmLaunch
	}

	m.startActivityLocked(r, inst, description, cause)

	return inst
}

// zoneLoad counts the instances of each zone of the group, in the group or in
// the warm pool.
func zoneLoad(r *groupRecord, warm bool) map[string]int {
	load := map[string]int{}
	for _, zone := range r.Group.AvailabilityZones {
		load[zone] = 0
	}

	for _, inst := range r.Instances {
		if _, ok := load[inst.AvailabilityZone]; ok && !inst.leaving() && inst.Warm == warm {
			load[inst.AvailabilityZone]++
		}
	}

	return load
}

// leastUsedZones orders the zones of the group, the one with the fewest
// instances first.
func leastUsedZones(r *groupRecord, warm bool) []string {
	load := zoneLoad(r, warm)

	return slices.SortedFunc(maps.Keys(load), func(a, b string) int {
		return cmp.Or(cmp.Compare(load[a], load[b]), cmp.Compare(a, b))
	})
}

// placementsOf lists where the instance can be launched, the best first.
func placementsOf(r *groupRecord, inst *instance) []Placement {
	subnets := subnetsOf(&r.Group)
	used := map[string]int{}

	for _, other := range r.Instances {
		if other != inst && !other.leaving() {
			used[other.SubnetID]++
		}
	}

	out := []Placement{}

	for _, zone := range inst.Zones {
		if len(subnets) == 0 {
			out = append(out, Placement{Zone: zone})

			continue
		}

		var inZone []string

		for _, subnet := range subnets {
			if r.SubnetZones[subnet] == zone {
				inZone = append(inZone, subnet)
			}
		}

		slices.SortStableFunc(inZone, func(a, b string) int { return cmp.Compare(used[a], used[b]) })

		for _, subnet := range inZone {
			out = append(out, Placement{Zone: zone, SubnetID: subnet})
		}
	}

	return out
}

// launchTags returns the tags an instance launched for the group carries.
func launchTags(r *groupRecord) map[string]string {
	tags := map[string]string{groupNameTag: r.Group.AutoScalingGroupName}

	for i := range r.Tags {
		if r.Tags[i].PropagateAtLaunch {
			tags[r.Tags[i].Key] = r.Tags[i].Value
		}
	}

	return tags
}

// scaleInLocked takes one unprotected instance out of service. A rebalance
// launches before it terminates, so as many surplus instances stay as are still
// launching for one.
func (m *MemoryStorage) scaleInLocked(r *groupRecord, current, desired int) bool {
	rebalancing := r.count(func(i *instance) bool {
		return i.Rebalance && i.counted() && i.Phase != phaseInService
	})
	if current-desired <= rebalancing {
		return false
	}

	victim := selectVictim(r, m.LaunchConfigurations, m.now())
	if victim == nil {
		return false
	}

	cause := m.capacityCauseLocked(r, "an instance was taken out of service in response to a difference between desired and actual capacity, shrinking the capacity from %d to %d", current, desired)

	returning := returnsToPool(r)

	m.beginTerminationLocked(r, victim, cause)
	victim.Returning = returning

	return true
}

func returnsToPool(r *groupRecord) bool {
	pool := r.WarmPool

	return pool != nil && !r.WarmPoolDeleting && pool.InstanceReusePolicy != nil &&
		pool.InstanceReusePolicy.ReuseOnScaleIn != nil && *pool.InstanceReusePolicy.ReuseOnScaleIn
}

// roomToReplace reports whether a replacement may be launched before the
// instance it replaces leaves. A rebalance may exceed the max size by 10
// percent or one instance, whichever is greater, and instances still leaving
// count toward it.
func roomToReplace(r *groupRecord) bool {
	present := r.count(func(i *instance) bool { return !i.Warm })

	return present < r.Group.MaxSize+max(r.Group.MaxSize/rebalanceMarginDivisor, 1)
}

// rebalanceLocked launches an instance of the purchase option the group has too
// few of, or else in the zone with the fewest, so that scaling in then removes
// one of those it has too many of.
func (m *MemoryStorage) rebalanceLocked(r *groupRecord) bool {
	if r.suspended(processAZRebalance) || r.suspended(processLaunch) || r.suspended(processTerminate) || r.waiting(launchForRebalance, m.now()) {
		return false
	}

	// A refresh replaces instances itself; what is then uneven follows it.
	if r.activeRefresh() != nil {
		return false
	}

	if r.count((*instance).counted) != r.Group.DesiredCapacity || !roomToReplace(r) {
		return false
	}

	for _, inst := range r.Instances {
		if inst.counted() && inst.Phase != phaseInService {
			return false
		}
	}

	if replace, spot := misdistributed(r); replace {
		cause := m.becausef("an instance was launched to match the instances distribution of the mixed instances policy")
		inst := m.launchLocked(r, false, leastUsedZones(r, false), cause)
		inst.Rebalance, inst.Spot = true, spot

		return true
	}

	crowded := crowdedInstance(r)
	if crowded == nil {
		return false
	}

	load := zoneLoad(r, false)
	zones := leastUsedZones(r, false)
	least := slices.DeleteFunc(zones, func(zone string) bool { return load[zone] > load[zones[0]] })

	if len(least) == 0 {
		return false
	}

	cause := m.becausef("an instance was launched to rebalance the instances over the availability zones")

	// The new instance takes the purchase option of the one it replaces.
	inst := m.launchLocked(r, false, least, cause)
	inst.Rebalance, inst.Spot = true, crowded.Spot

	return true
}

// crowdedInstance returns an unprotected instance that is in a zone the group
// no longer uses, or in a zone with too many instances, or nil if the zones are
// balanced.
func crowdedInstance(r *groupRecord) *instance {
	load := zoneLoad(r, false)
	if len(load) == 0 {
		return nil
	}

	counts := slices.Collect(maps.Values(load))
	most, fewest := slices.Max(counts), slices.Min(counts)

	for _, inst := range r.Instances {
		if !inst.counted() || inst.Protected {
			continue
		}

		n, used := load[inst.AvailabilityZone]
		if !used || (n == most && most-fewest >= rebalanceSpread) {
			return inst
		}
	}

	return nil
}

// warmPoolTarget returns how many instances the warm pool should hold.
func warmPoolTarget(r *groupRecord) int {
	prepared := r.Group.MaxSize
	if limit := r.WarmPool.MaxGroupPreparedCapacity; limit != nil {
		prepared = *limit
	}

	return max(r.WarmPool.MinSize, prepared-r.Group.DesiredCapacity)
}

// fillWarmPoolLocked launches or terminates one instance to bring the warm pool
// to its size.
func (m *MemoryStorage) fillWarmPoolLocked(r *groupRecord) bool {
	if r.WarmPool == nil {
		return false
	}

	if r.WarmPoolDeleting {
		if r.count(func(i *instance) bool { return i.Warm }) == 0 {
			r.WarmPool, r.WarmPoolDeleting = nil, false
		}

		return false
	}

	target := warmPoolTarget(r)
	pooled := r.count(func(i *instance) bool { return i.pooled() || i.Returning })

	switch {
	case pooled < target && !r.suspended(processLaunch) && !r.waiting(launchForWarmPool, m.now()):
		m.launchLocked(r, true, leastUsedZones(r, true), m.becausef("an instance was launched to fill the warm pool to %d instances", target))

		return true
	case pooled > target && !r.suspended(processTerminate):
		return m.shrinkWarmPoolLocked(r, target)
	default:
		return false
	}
}

func (m *MemoryStorage) shrinkWarmPoolLocked(r *groupRecord, target int) bool {
	for _, inst := range slices.Backward(r.Instances) {
		if inst.pooled() && !inst.busy && inst.ID != "" {
			m.beginTerminationLocked(r, inst, m.becausef("an instance was taken out of the warm pool to shrink it to %d instances", target))

			return true
		}
	}

	return false
}
