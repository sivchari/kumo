package autoscaling

import "testing"

func TestNormalizePolicy_Cooldown(t *testing.T) {
	t.Parallel()

	number := func(v int) *int { return &v }
	target := 50.0
	step := func() *ScalingPolicy {
		return &ScalingPolicy{
			PolicyType:      policyStep,
			AdjustmentType:  adjustChangeInCapacity,
			StepAdjustments: []StepAdjustment{{ScalingAdjustment: 1}},
		}
	}
	tracking := func() *ScalingPolicy {
		return &ScalingPolicy{
			PolicyType: policyTargetTracking,
			TargetTrackingConfiguration: &TargetTrackingConfiguration{
				PredefinedMetricSpecification: &PredefinedMetric{PredefinedMetricType: "ASGAverageCPUUtilization"},
				TargetValue:                   &target,
			},
		}
	}

	tests := []struct {
		name     string
		policy   *ScalingPolicy
		cooldown int
		rejected bool
	}{
		{name: "step placeholder", policy: step()},
		{name: "tracking placeholder", policy: tracking()},
		{name: "step cooldown", policy: step(), cooldown: 60, rejected: true},
		{name: "tracking cooldown", policy: tracking(), cooldown: 60, rejected: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			p := tt.policy
			p.AutoScalingGroupName, p.PolicyName, p.Cooldown = testGroup, "policy", number(tt.cooldown)

			err := normalizePolicy(p)
			if (err != nil) != tt.rejected {
				t.Fatalf("normalizePolicy() = %v, rejected %t", err, tt.rejected)
			}

			if err == nil && p.Cooldown != nil {
				t.Errorf("the placeholder was kept: %d", *p.Cooldown)
			}
		})
	}
}
