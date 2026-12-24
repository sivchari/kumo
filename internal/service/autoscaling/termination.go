package autoscaling

import (
	"cmp"
	"slices"
	"strconv"
	"time"
)

// Termination policies.
const (
	terminationDefault                   = "Default"
	terminationAllocationStrategy        = "AllocationStrategy"
	terminationOldestLaunchTemplate      = "OldestLaunchTemplate"
	terminationOldestLaunchConfiguration = "OldestLaunchConfiguration"
	terminationClosestToNextInstanceHour = "ClosestToNextInstanceHour"
	terminationNewestInstance            = "NewestInstance"
	terminationOldestInstance            = "OldestInstance"
)

// terminationPolicyTypes lists the predefined termination policies.
func terminationPolicyTypes() []string {
	return []string{
		terminationAllocationStrategy,
		terminationClosestToNextInstanceHour,
		terminationDefault,
		terminationNewestInstance,
		terminationOldestInstance,
		terminationOldestLaunchConfiguration,
		terminationOldestLaunchTemplate,
	}
}

// selectVictim picks the instance to scale in: the purchase option a mixed
// instances policy has too many of comes first, then zone balance, then the
// termination policies of the group. It returns nil if every instance is
// protected or in use.
func selectVictim(r *groupRecord, configs map[string]*LaunchConfiguration, now time.Time) *instance {
	candidates := []*instance{}

	for _, inst := range r.Instances {
		if inst.counted() && !inst.Ahead && !inst.Protected && !inst.busy && inst.ID != "" {
			candidates = append(candidates, inst)
		}
	}

	// Around a refresh, one that does not serve goes first: taking it out costs
	// no capacity.
	if r.activeRefresh() != nil || r.IdleFirst {
		if idle := filterInstances(candidates, func(i *instance) bool { return !i.serving() }); len(idle) > 0 {
			candidates = idle
		}
	}

	// Removing one a refresh is replacing anyway saves replacing it.
	if stale := filterInstances(candidates, r.stale); len(stale) > 0 {
		candidates = stale
	}

	candidates = zoneCandidates(r, excessCandidates(r, candidates))

	for _, policy := range r.Group.TerminationPolicies {
		candidates = applyTerminationPolicy(policy, r, candidates, configs, now)
	}

	if len(candidates) == 0 {
		return nil
	}

	return slices.MinFunc(candidates, func(a, b *instance) int { return cmp.Compare(a.Key, b.Key) })
}

// zoneCandidates narrows the candidates to the zones the group no longer uses,
// or else to the zones holding the most instances.
func zoneCandidates(r *groupRecord, candidates []*instance) []*instance {
	load := zoneLoad(r, false)

	removed := filterInstances(candidates, func(i *instance) bool {
		_, used := load[i.AvailabilityZone]

		return !used
	})
	if len(removed) > 0 {
		return removed
	}

	most := 0
	for _, inst := range candidates {
		most = max(most, load[inst.AvailabilityZone])
	}

	return filterInstances(candidates, func(i *instance) bool { return load[i.AvailabilityZone] == most })
}

func filterInstances(instances []*instance, keep func(*instance) bool) []*instance {
	out := []*instance{}

	for _, inst := range instances {
		if keep(inst) {
			out = append(out, inst)
		}
	}

	return out
}

// best keeps the instances that rank highest.
func best(instances []*instance, rank func(*instance) int64) []*instance {
	if len(instances) == 0 {
		return instances
	}

	highest := rank(instances[0])
	for _, inst := range instances[1:] {
		highest = max(highest, rank(inst))
	}

	return filterInstances(instances, func(i *instance) bool { return rank(i) == highest })
}

// applyTerminationPolicy narrows the candidates to the ones the policy prefers.
func applyTerminationPolicy(policy string, r *groupRecord, candidates []*instance, configs map[string]*LaunchConfiguration, now time.Time) []*instance {
	switch policy {
	case terminationDefault:
		if templateOf(r.launching()) == nil {
			candidates = oldestConfiguration(r, candidates, configs)
		} else {
			candidates = oldestTemplate(r, lowestPriority(r, candidates), configs)
		}

		return closestToNextHour(candidates, now)
	case terminationAllocationStrategy:
		return lowestPriority(r, candidates)
	case terminationOldestLaunchTemplate:
		if templateOf(r.launching()) == nil {
			return candidates
		}

		return oldestTemplate(r, candidates, configs)
	case terminationOldestLaunchConfiguration:
		return oldestConfiguration(r, candidates, configs)
	case terminationClosestToNextInstanceHour:
		return closestToNextHour(candidates, now)
	case terminationNewestInstance:
		return best(candidates, func(i *instance) int64 { return i.LaunchedAt.UnixNano() })
	case terminationOldestInstance:
		return best(candidates, func(i *instance) int64 { return -i.LaunchedAt.UnixNano() })
	default:
		return candidates
	}
}

// oldestConfiguration prefers instances of a launch configuration the group no
// longer uses, the oldest configuration first. A deleted or unknown one counts
// as the oldest.
func oldestConfiguration(r *groupRecord, candidates []*instance, configs map[string]*LaunchConfiguration) []*instance {
	outdated := filterInstances(candidates, func(i *instance) bool {
		return i.LaunchConfigurationName != r.launching().LaunchConfigurationName
	})
	if len(outdated) == 0 {
		return candidates
	}

	return best(outdated, func(i *instance) int64 {
		if lc, ok := configs[i.LaunchConfigurationName]; ok {
			return -lc.CreatedTime.UnixNano()
		}

		return 0
	})
}

// lowestPriority prefers the instances whose type comes last in the overrides
// of a mixed instances policy, or is not among them.
func lowestPriority(r *groupRecord, candidates []*instance) []*instance {
	types := overridesOf(r.launching())

	return best(candidates, func(i *instance) int64 {
		if n := slices.Index(types, i.InstanceType); n >= 0 {
			return int64(n)
		}

		return int64(len(types))
	})
}

// oldestTemplate prefers, for a group of a launch template, instances launched
// without one, then those of another template, then those of the lowest version
// of its template.
func oldestTemplate(r *groupRecord, candidates []*instance, configs map[string]*LaunchConfiguration) []*instance {
	without := filterInstances(candidates, func(i *instance) bool { return i.LaunchTemplate == nil })
	if len(without) > 0 {
		return oldestConfiguration(r, without, configs)
	}

	id := templateOf(r.launching()).LaunchTemplateID

	other := filterInstances(candidates, func(i *instance) bool { return i.LaunchTemplate.LaunchTemplateID != id })
	if len(other) > 0 {
		return other
	}

	return best(candidates, func(i *instance) int64 {
		// The version of a launched instance is always a number.
		version, _ := strconv.ParseInt(i.LaunchTemplate.Version, 10, 64)

		return -version
	})
}

// closestToNextHour prefers the instance closest to its next billing hour.
func closestToNextHour(candidates []*instance, now time.Time) []*instance {
	return best(candidates, func(i *instance) int64 {
		return int64(now.Sub(i.LaunchedAt) % time.Hour)
	})
}
