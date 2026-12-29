package autoscaling

import (
	"context"
	"maps"
	"slices"
	"strings"
)

// Scaling policy types.
const (
	policySimple         = "SimpleScaling"
	policyStep           = "StepScaling"
	policyTargetTracking = "TargetTrackingScaling"
)

const (
	aggregationAverage  = "Average"
	maxPoliciesPerGroup = 50
)

// PutScalingPolicy creates or replaces a scaling policy and returns its ARN.
func (m *MemoryStorage) PutScalingPolicy(_ context.Context, policy *ScalingPolicy) (string, error) {
	stored := clone(policy)
	if err := normalizePolicy(stored); err != nil {
		return "", err
	}

	err := m.withGroup(stored.AutoScalingGroupName, func(r *groupRecord) error {
		if previous, ok := r.Policies[stored.PolicyName]; ok {
			stored.PolicyARN = previous.PolicyARN
		} else {
			if len(r.Policies) >= maxPoliciesPerGroup {
				return newError(codeLimitExceeded, "A group holds at most %d scaling policies", maxPoliciesPerGroup)
			}

			stored.PolicyARN = m.arn("scalingPolicy:" + newID() + ":autoScalingGroupName/" + stored.AutoScalingGroupName + ":policyName/" + stored.PolicyName)
		}

		r.Policies[stored.PolicyName] = stored

		return nil
	})
	if err != nil {
		return "", err
	}

	return stored.PolicyARN, nil
}

// normalizePolicy fills the defaults of a policy and checks the members its
// type allows.
func normalizePolicy(p *ScalingPolicy) error {
	if p.AutoScalingGroupName == "" {
		return required(memberGroupName)
	}

	if p.PolicyName == "" {
		return required("PolicyName")
	}

	if p.PolicyType == "" {
		p.PolicyType = policySimple
	}

	if p.Enabled == nil {
		enabled := true
		p.Enabled = &enabled
	}

	if p.MinAdjustmentMagnitude == nil {
		p.MinAdjustmentMagnitude = p.MinAdjustmentStep
	}

	p.PolicyARN = ""

	// AWS accepts a zero cooldown as a placeholder on the types without one;
	// Terraform sends it on every update.
	if p.PolicyType != policySimple && p.Cooldown != nil && *p.Cooldown == 0 {
		p.Cooldown = nil
	}

	switch p.PolicyType {
	case policySimple:
		return checkSimplePolicy(p)
	case policyStep:
		return checkStepPolicy(p)
	case policyTargetTracking:
		return checkTargetTrackingPolicy(p)
	default:
		return validationError("PolicyType %s is not supported, use %s, %s or %s", p.PolicyType, policySimple, policyStep, policyTargetTracking)
	}
}

func checkSimplePolicy(p *ScalingPolicy) error {
	if err := checkAdjustmentType(p); err != nil {
		return err
	}

	if p.ScalingAdjustment == nil {
		return required("ScalingAdjustment")
	}

	if len(p.StepAdjustments) > 0 {
		return validationError("StepAdjustments are only valid for %s", policyStep)
	}

	return nil
}

func checkStepPolicy(p *ScalingPolicy) error {
	if err := checkAdjustmentType(p); err != nil {
		return err
	}

	if p.ScalingAdjustment != nil || p.Cooldown != nil {
		return validationError("ScalingAdjustment and Cooldown are only valid for %s", policySimple)
	}

	if len(p.StepAdjustments) == 0 {
		return required("StepAdjustments")
	}

	if p.MetricAggregationType == "" {
		p.MetricAggregationType = aggregationAverage
	}

	return nil
}

func checkTargetTrackingPolicy(p *ScalingPolicy) error {
	config := p.TargetTrackingConfiguration

	switch {
	case config == nil || config.TargetValue == nil:
		return required("TargetTrackingConfiguration.TargetValue")
	case (config.PredefinedMetricSpecification == nil) == (config.CustomizedMetricSpecification == nil):
		return validationError("Exactly one of PredefinedMetricSpecification and CustomizedMetricSpecification is required")
	case p.AdjustmentType != "" || p.ScalingAdjustment != nil || len(p.StepAdjustments) > 0 || p.Cooldown != nil:
		return validationError("Adjustment members are not valid for %s", policyTargetTracking)
	}

	if config.DisableScaleIn == nil {
		disabled := false
		config.DisableScaleIn = &disabled
	}

	return nil
}

func checkAdjustmentType(p *ScalingPolicy) error {
	known := []string{adjustChangeInCapacity, adjustExactCapacity, adjustPercentChange}
	if !slices.Contains(known, p.AdjustmentType) {
		return validationError("AdjustmentType must be one of %s", strings.Join(known, ", "))
	}

	if p.MinAdjustmentMagnitude != nil && p.AdjustmentType != adjustPercentChange {
		return validationError("MinAdjustmentMagnitude is only valid with %s", adjustPercentChange)
	}

	return nil
}

// DescribePolicies returns the policies the request selects, ordered by group
// and name.
func (m *MemoryStorage) DescribePolicies(_ context.Context, req *DescribePoliciesRequest) ([]*ScalingPolicy, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	out := []*ScalingPolicy{}

	for _, group := range m.groupNamesLocked() {
		if req.AutoScalingGroupName != "" && group != req.AutoScalingGroupName {
			continue
		}

		policies := m.GroupRecords[group].Policies

		for _, name := range slices.Sorted(maps.Keys(policies)) {
			if policySelected(policies[name], req) {
				out = append(out, clone(policies[name]))
			}
		}
	}

	return out, nil
}

func policySelected(p *ScalingPolicy, req *DescribePoliciesRequest) bool {
	named := len(req.PolicyNames) == 0 ||
		slices.Contains(req.PolicyNames, p.PolicyName) || slices.Contains(req.PolicyNames, p.PolicyARN)

	return named && (len(req.PolicyTypes) == 0 || slices.Contains(req.PolicyTypes, p.PolicyType))
}

// findPolicyLocked returns the policy the name or ARN identifies.
func (m *MemoryStorage) findPolicyLocked(group, policy string) (*groupRecord, *ScalingPolicy, error) {
	if policy == "" {
		return nil, nil, required("PolicyName")
	}

	if !strings.HasPrefix(policy, "arn:") && group == "" {
		return nil, nil, required(memberGroupName)
	}

	for name, r := range m.GroupRecords {
		if group != "" && name != group {
			continue
		}

		for _, p := range r.Policies {
			if p.PolicyName == policy || p.PolicyARN == policy {
				return r, p, nil
			}
		}
	}

	return nil, nil, validationError("Scaling policy %s not found", policy)
}

// DeletePolicy deletes a scaling policy.
func (m *MemoryStorage) DeletePolicy(_ context.Context, group, policy string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	r, p, err := m.findPolicyLocked(group, policy)
	if err != nil {
		return err
	}

	delete(r.Policies, p.PolicyName)
	m.saveLocked()

	return nil
}

// ExecutePolicy changes the desired capacity as a simple or step scaling
// policy says, within the bounds of the group.
func (m *MemoryStorage) ExecutePolicy(_ context.Context, req *ExecutePolicyRequest) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	r, p, err := m.findPolicyLocked(req.AutoScalingGroupName, req.PolicyName)
	if err != nil {
		return err
	}

	// The policy adjusts the capacity a scheduled run that is due leaves.
	m.runScheduledLocked(r)

	adjustment, cooldown, err := m.adjustmentLocked(r, p, req)
	if err != nil {
		return err
	}

	magnitude := 0
	if p.MinAdjustmentMagnitude != nil {
		magnitude = *p.MinAdjustmentMagnitude
	}

	current := r.Group.DesiredCapacity
	desired := adjustCapacity(current, p.AdjustmentType, adjustment, magnitude)
	desired = min(max(desired, r.Group.MinSize), r.Group.MaxSize)

	m.setDesiredLocked(r, desired, cooldown, "a user request executed policy "+p.PolicyName+" changing the desired capacity")
	r.backoff = nil

	m.saveLocked()

	return nil
}

// adjustmentLocked returns the adjustment the execution applies and the
// cooldown it starts.
func (m *MemoryStorage) adjustmentLocked(r *groupRecord, p *ScalingPolicy, req *ExecutePolicyRequest) (adjustment, cooldown int, err error) {
	hasMetric := req.MetricValue != nil || req.BreachThreshold != nil

	switch p.PolicyType {
	case policySimple:
		if hasMetric {
			return 0, 0, validationError("MetricValue and BreachThreshold are not supported for %s", policySimple)
		}

		if req.HonorCooldown && m.now().Before(r.CooldownUntil) {
			return 0, 0, cooldownError(r)
		}

		cooldown = r.Group.DefaultCooldown
		if p.Cooldown != nil {
			cooldown = *p.Cooldown
		}

		return *p.ScalingAdjustment, cooldown, nil
	case policyStep:
		if req.MetricValue == nil || req.BreachThreshold == nil {
			return 0, 0, validationError("MetricValue and BreachThreshold are required for %s", policyStep)
		}

		if req.HonorCooldown {
			return 0, 0, validationError("HonorCooldown is not supported for %s", policyStep)
		}

		adjustment, err = stepAdjustment(p.StepAdjustments, *req.MetricValue-*req.BreachThreshold)

		return adjustment, 0, err
	default:
		return 0, 0, validationError("kumo executes only %s and %s policies", policySimple, policyStep)
	}
}
