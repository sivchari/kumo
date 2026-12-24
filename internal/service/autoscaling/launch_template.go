package autoscaling

import (
	"context"
	"fmt"
	"slices"
)

// Allocation strategies of a mixed instances policy.
const (
	allocationPrioritized         = "prioritized"
	allocationLowestPrice         = "lowest-price"
	allocationCapacityOptimized   = "capacity-optimized"
	allocationCapacityPrioritized = "capacity-optimized-prioritized"
	allocationPriceCapacity       = "price-capacity-optimized"
)

// Bounds and defaults of a mixed instances policy.
const (
	maxOverrides             = 40
	defaultSpotInstancePools = 2
	maxSpotInstancePools     = 20
	allOnDemand              = 100
	unitWeight               = "1"
)

const sourceMembers = "LaunchTemplate, LaunchConfigurationName, InstanceId or MixedInstancesPolicy"

// InvalidTemplate reports a launch template a group cannot launch from.
func InvalidTemplate(reason string) *Error {
	return validationError("You must use a valid fully-formed launch template. %s", reason)
}

// checkSources fails a request that names more than one thing to launch from.
func checkSources(s *GroupSettings, instanceID string) error {
	named := 0

	for _, set := range []bool{s.LaunchConfigurationName != "", s.LaunchTemplate != nil, s.MixedInstancesPolicy != nil, instanceID != ""} {
		if set {
			named++
		}
	}

	if named > 1 {
		return validationError("Valid requests must contain either %s parameter.", sourceMembers)
	}

	return nil
}

// checkSpecification checks that a request names one launch template.
func checkSpecification(spec *LaunchTemplateSpecification) error {
	if (spec.LaunchTemplateID == "") == (spec.LaunchTemplateName == "") {
		return validationError("Valid requests must contain either launchTemplateId or LaunchTemplateName")
	}

	return nil
}

// templateOf returns the launch template a group launches from, or nil for a
// group of a launch configuration.
func templateOf(g *Group) *LaunchTemplateSpecification {
	if policy := g.MixedInstancesPolicy; policy != nil && policy.LaunchTemplate != nil {
		return policy.LaunchTemplate.LaunchTemplateSpecification
	}

	return g.LaunchTemplate
}

// overridesOf returns the instance types of the mixed instances policy of a
// group, the one of the highest priority first.
func overridesOf(g *Group) []string {
	policy := g.MixedInstancesPolicy
	if policy == nil || policy.LaunchTemplate == nil {
		return nil
	}

	types := make([]string, 0, len(policy.LaunchTemplate.Overrides))
	for i := range policy.LaunchTemplate.Overrides {
		types = append(types, policy.LaunchTemplate.Overrides[i].InstanceType)
	}

	return types
}

// resolveTemplate checks the launch template a request names in EC2 and fills
// the ID and name of its specification. current is the group being updated, or
// nil for a new one.
func (s *Service) resolveTemplate(ctx context.Context, current *Group, settings *GroupSettings) error {
	if spec := settings.LaunchTemplate; spec != nil {
		if err := checkSpecification(spec); err != nil {
			return err
		}

		_, err := s.useTemplate(ctx, spec, spec, true)

		return err
	}

	change := settings.MixedInstancesPolicy
	if change == nil {
		return nil
	}

	var previous *MixedInstancesPolicy
	if current != nil {
		previous = current.MixedInstancesPolicy
	}

	if err := checkPolicyChange(change); err != nil {
		return err
	}

	merged := mergePolicy(previous, change)
	if merged.LaunchTemplate == nil || merged.LaunchTemplate.LaunchTemplateSpecification == nil {
		return validationError("A MixedInstancesPolicy requires a LaunchTemplate with a LaunchTemplateSpecification")
	}

	if change.LaunchTemplate == nil {
		return nil
	}

	named := change.LaunchTemplate.LaunchTemplateSpecification
	if named != nil {
		if err := checkSpecification(named); err != nil {
			return err
		}
	}

	template, err := s.useTemplate(ctx, merged.LaunchTemplate.LaunchTemplateSpecification, named, len(merged.LaunchTemplate.Overrides) == 0)
	if err != nil {
		return err
	}

	if template.Spot {
		return IncompatibleSpot()
	}

	return nil
}

// IncompatibleSpot reports a launch template that requests Spot Instances in a
// mixed instances group.
func IncompatibleSpot() *Error {
	return validationError("Incompatible launch template: You cannot use a launch template that is set to request Spot Instances (InstanceMarketOptions) " +
		"when you configure an Auto Scaling group with a mixed instances policy. Add a different launch template to the group and try again.")
}

// useTemplate resolves spec, checks that a group can launch from it, and
// stores the ID and name of the template in named, which may be nil.
func (s *Service) useTemplate(ctx context.Context, spec, named *LaunchTemplateSpecification, needsType bool) (*Template, error) {
	template, err := s.compute.Template(ctx, spec)
	if err != nil {
		return nil, fmt.Errorf("failed to read the launch template: %w", err)
	}

	switch {
	case template.ImageID == "":
		return nil, InvalidTemplate("The request must contain the parameter ImageId")
	case needsType && template.InstanceType == "":
		return nil, InvalidTemplate("The request must contain the parameter InstanceType")
	case template.HostID:
		return nil, validationError("Incompatible launch template: Tenancy host ID is not supported for Auto Scaling.")
	case template.HostAffinity:
		return nil, validationError("Incompatible launch template: Auto Scaling does not support host placement affinity.")
	}

	if named != nil {
		named.LaunchTemplateID, named.LaunchTemplateName = template.ID, template.Name
	}

	return template, nil
}

// checkPolicyChange checks the members a request carries of a mixed instances
// policy.
func checkPolicyChange(p *MixedInstancesPolicy) error {
	if t := p.LaunchTemplate; t != nil {
		if err := checkOverrides(t.Overrides); err != nil {
			return err
		}
	}

	if d := p.InstancesDistribution; d != nil {
		return checkDistribution(d)
	}

	return nil
}

func checkOverrides(overrides []LaunchTemplateOverride) error {
	if len(overrides) > maxOverrides {
		return validationError("A mixed instances policy holds at most %d overrides", maxOverrides)
	}

	weighted := isWeighted(overrides)

	for i := range overrides {
		o := &overrides[i]

		switch {
		case o.InstanceRequirements != nil:
			return validationError("InstanceRequirements is not supported by kumo, use InstanceType")
		// A weight of one for every type is the same as counting instances.
		case weighted && o.WeightedCapacity != unitWeight:
			return validationError("Only a WeightedCapacity of %s in every override is supported by kumo", unitWeight)
		case o.LaunchTemplateSpecification != nil:
			return validationError("A LaunchTemplateSpecification in an override is not supported by kumo")
		case o.ImageID != "":
			return validationError("ImageId in an override is not supported by kumo")
		case o.InstanceType == "":
			return required("InstanceType")
		}
	}

	return nil
}

// isWeighted reports whether the overrides use instance weighting.
func isWeighted(overrides []LaunchTemplateOverride) bool {
	return slices.ContainsFunc(overrides, func(o LaunchTemplateOverride) bool { return o.WeightedCapacity != "" })
}

// checkWarmPoolPolicy fails a group whose mixed instances policy does not allow
// a warm pool.
func checkWarmPoolPolicy(g *Group) error {
	if usesSpot(g) {
		return validationError("Warm pools don't support Spot Instances within mixed instance groups. The mixed instances policy must be configured for On-Demand Instances only.")
	}

	if p := g.MixedInstancesPolicy; p != nil && p.LaunchTemplate != nil && isWeighted(p.LaunchTemplate.Overrides) {
		return validationError("Warm pools aren't supported with weighted mixed instance groups.")
	}

	return nil
}

func checkDistribution(d *InstancesDistribution) error {
	if d.DistributionSegments != nil {
		return validationError("DistributionSegments is not supported by kumo")
	}

	if err := checkStrategies(d); err != nil {
		return err
	}

	switch {
	case d.OnDemandBaseCapacity != nil && *d.OnDemandBaseCapacity < 0:
		return validationError("OnDemandBaseCapacity must not be negative")
	case d.OnDemandPercentageAboveBaseCapacity != nil && (*d.OnDemandPercentageAboveBaseCapacity < 0 || *d.OnDemandPercentageAboveBaseCapacity > allOnDemand):
		return validationError("OnDemandPercentageAboveBaseCapacity must be 0 to %d", allOnDemand)
	case d.SpotInstancePools != nil && (*d.SpotInstancePools < 1 || *d.SpotInstancePools > maxSpotInstancePools):
		return validationError("SpotInstancePools must be 1 to %d", maxSpotInstancePools)
	default:
		return nil
	}
}

func checkStrategies(d *InstancesDistribution) error {
	spot := []string{allocationLowestPrice, allocationCapacityOptimized, allocationCapacityPrioritized, allocationPriceCapacity}

	switch {
	case d.OnDemandAllocationStrategy == allocationLowestPrice:
		return validationError("OnDemandAllocationStrategy %s is not supported: kumo has no prices. Use %s.", allocationLowestPrice, allocationPrioritized)
	case d.OnDemandAllocationStrategy != "" && d.OnDemandAllocationStrategy != allocationPrioritized:
		return validationError("Invalid OnDemandAllocationStrategy: %s", d.OnDemandAllocationStrategy)
	case d.SpotAllocationStrategy != "" && !slices.Contains(spot, d.SpotAllocationStrategy):
		return validationError("Invalid SpotAllocationStrategy: %s", d.SpotAllocationStrategy)
	default:
		return nil
	}
}

// mergePolicy applies the members of change to the policy a group has, which
// may be nil, and fills the defaults of the instances distribution.
func mergePolicy(current, change *MixedInstancesPolicy) *MixedInstancesPolicy {
	out := &MixedInstancesPolicy{}
	if current != nil {
		out = clone(current)
	}

	if t := change.LaunchTemplate; t != nil {
		if out.LaunchTemplate == nil {
			out.LaunchTemplate = &MixedLaunchTemplate{}
		}

		assignSet(&out.LaunchTemplate.LaunchTemplateSpecification, t.LaunchTemplateSpecification)

		if t.Overrides != nil {
			out.LaunchTemplate.Overrides = t.Overrides
		}
	}

	out.InstancesDistribution = mergeDistribution(out.InstancesDistribution, change.InstancesDistribution)

	return out
}

func mergeDistribution(current, change *InstancesDistribution) *InstancesDistribution {
	base, percentage := 0, allOnDemand
	out := InstancesDistribution{
		OnDemandAllocationStrategy:          allocationPrioritized,
		OnDemandBaseCapacity:                &base,
		OnDemandPercentageAboveBaseCapacity: &percentage,
		SpotAllocationStrategy:              allocationLowestPrice,
	}

	for _, d := range []*InstancesDistribution{current, change} {
		if d == nil {
			continue
		}

		assignSet(&out.OnDemandAllocationStrategy, d.OnDemandAllocationStrategy)
		assignSet(&out.OnDemandBaseCapacity, d.OnDemandBaseCapacity)
		assignSet(&out.OnDemandPercentageAboveBaseCapacity, d.OnDemandPercentageAboveBaseCapacity)
		assignSet(&out.SpotAllocationStrategy, d.SpotAllocationStrategy)
		assignSet(&out.SpotInstancePools, d.SpotInstancePools)
		assignSet(&out.SpotMaxPrice, d.SpotMaxPrice)
	}

	// An empty maximum price removes it.
	if out.SpotMaxPrice != nil && *out.SpotMaxPrice == "" {
		out.SpotMaxPrice = nil
	}

	switch {
	case out.SpotAllocationStrategy != allocationLowestPrice:
		out.SpotInstancePools = nil
	case out.SpotInstancePools == nil:
		pools := defaultSpotInstancePools
		out.SpotInstancePools = &pools
	}

	return &out
}

// checkPools fails a request that names Spot pools for a strategy that has
// none.
func checkPools(change *MixedInstancesPolicy, merged *InstancesDistribution) error {
	if d := change.InstancesDistribution; d != nil && d.SpotInstancePools != nil && merged.SpotAllocationStrategy != allocationLowestPrice {
		return validationError("SpotInstancePools is only valid with the %s SpotAllocationStrategy", allocationLowestPrice)
	}

	return nil
}

// applyLaunchSource makes g launch from what the request names, and nothing
// else.
func applyLaunchSource(g *Group, s *GroupSettings) error {
	switch {
	case s.LaunchConfigurationName != "":
		g.LaunchConfigurationName = s.LaunchConfigurationName
		g.LaunchTemplate, g.MixedInstancesPolicy = nil, nil
	case s.LaunchTemplate != nil:
		g.LaunchTemplate = clone(s.LaunchTemplate)
		g.LaunchConfigurationName, g.MixedInstancesPolicy = "", nil
	case s.MixedInstancesPolicy != nil:
		merged := mergePolicy(g.MixedInstancesPolicy, s.MixedInstancesPolicy)
		if err := checkPools(s.MixedInstancesPolicy, merged.InstancesDistribution); err != nil {
			return err
		}

		g.MixedInstancesPolicy = merged
		g.LaunchConfigurationName, g.LaunchTemplate = "", nil
	}

	return nil
}
