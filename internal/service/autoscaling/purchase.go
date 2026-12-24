package autoscaling

// percent is what the percentages of an instances distribution are out of.
const percent = 100

// onDemandTarget returns how many of n instances the distribution wants
// On-Demand: the base first, then the percentage of the rest, rounded up.
func onDemandTarget(d *InstancesDistribution, n int) int {
	base := min(n, *d.OnDemandBaseCapacity)

	return base + ((n-base)**d.OnDemandPercentageAboveBaseCapacity+percent-1)/percent
}

// usesSpot reports whether the policy of a group asks for Spot Instances.
func usesSpot(g *Group) bool {
	return g.MixedInstancesPolicy != nil && *g.MixedInstancesPolicy.InstancesDistribution.OnDemandPercentageAboveBaseCapacity < allOnDemand
}

// purchase returns how many instances the group holds, and how many of them
// are On-Demand.
func purchase(r *groupRecord) (total, onDemand int) {
	return r.count((*instance).counted), r.count(func(i *instance) bool { return i.counted() && !i.Spot })
}

// nextIsSpot reports whether the next instance of a group is a Spot one. During
// a refresh the replacements make up the distribution on their own.
func nextIsSpot(r *groupRecord) bool {
	policy := r.launching().MixedInstancesPolicy
	if policy == nil {
		return false
	}

	total, onDemand := purchase(r)

	if r.activeRefresh() != nil {
		total = r.count(func(i *instance) bool { return i.counted() && i.Generation == r.Generation })
		onDemand = r.count(func(i *instance) bool { return i.counted() && i.Generation == r.Generation && !i.Spot })
	}

	return onDemand >= onDemandTarget(policy.InstancesDistribution, total+1)
}

// excessCandidates narrows the candidates of a scale in to the purchase option
// the group holds too many of, once it is one instance smaller.
func excessCandidates(r *groupRecord, candidates []*instance) []*instance {
	policy := r.Group.MixedInstancesPolicy
	if policy == nil {
		return candidates
	}

	total, onDemand := purchase(r)
	spot := onDemand <= onDemandTarget(policy.InstancesDistribution, total-1)

	excess := filterInstances(candidates, func(i *instance) bool { return i.Spot == spot })
	if len(excess) == 0 {
		return candidates
	}

	return excess
}

// misdistributed reports whether replacing an unprotected instance would bring
// the group closer to its distribution, and whether the replacement is a Spot
// Instance.
func misdistributed(r *groupRecord) (replace, spot bool) {
	policy := r.Group.MixedInstancesPolicy
	if policy == nil {
		return false, false
	}

	total, onDemand := purchase(r)

	target := onDemandTarget(policy.InstancesDistribution, total)
	if onDemand == target {
		return false, false
	}

	spot = onDemand > target

	// The instance to replace is of the other purchase option than the new one.
	for _, inst := range r.Instances {
		if inst.counted() && !inst.Protected && inst.Spot != spot {
			return true, spot
		}
	}

	return false, false
}
