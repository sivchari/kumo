package autoscaling

import (
	"net/url"
	"reflect"
	"testing"
)

func TestAdjustCapacity_Rounding(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name                                    string
		current, adjustment, minMagnitude, want int
		kind                                    string
	}{
		{name: "change", current: 3, adjustment: 2, want: 5, kind: adjustChangeInCapacity},
		{name: "exact", current: 3, adjustment: 7, want: 7, kind: adjustExactCapacity},
		{name: "fraction above one rounds down", current: 10, adjustment: 25, want: 12, kind: adjustPercentChange},
		{name: "fraction below one counts as one", current: 2, adjustment: 25, want: 3, kind: adjustPercentChange},
		{name: "negative fraction below one removes one", current: 2, adjustment: -25, want: 1, kind: adjustPercentChange},
		{name: "negative rounds toward zero", current: 10, adjustment: -67, want: 4, kind: adjustPercentChange},
		{name: "magnitude floor out", current: 4, adjustment: 25, minMagnitude: 2, want: 6, kind: adjustPercentChange},
		{name: "magnitude floor in", current: 4, adjustment: -25, minMagnitude: 2, want: 2, kind: adjustPercentChange},
		{name: "magnitude from zero capacity", adjustment: 25, minMagnitude: 2, want: 2, kind: adjustPercentChange},
		{name: "zero percent", current: 4, minMagnitude: 2, want: 4, kind: adjustPercentChange},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := adjustCapacity(tt.current, tt.kind, tt.adjustment, tt.minMagnitude); got != tt.want {
				t.Errorf("adjustCapacity(%d, %s, %d, %d) = %d, want %d",
					tt.current, tt.kind, tt.adjustment, tt.minMagnitude, got, tt.want)
			}
		})
	}
}

func TestStepAdjustment_Bounds(t *testing.T) {
	t.Parallel()

	bound := func(v float64) *float64 { return &v }
	steps := []StepAdjustment{
		{MetricIntervalLowerBound: bound(0), MetricIntervalUpperBound: bound(10), ScalingAdjustment: 1},
		{MetricIntervalLowerBound: bound(10), ScalingAdjustment: 2},
		{MetricIntervalLowerBound: bound(-10), MetricIntervalUpperBound: bound(0), ScalingAdjustment: -1},
		{MetricIntervalUpperBound: bound(-10), ScalingAdjustment: -2},
	}

	tests := []struct {
		difference float64
		want       int
	}{
		{difference: 0, want: 1},
		{difference: 9.9, want: 1},
		{difference: 10, want: 2},
		{difference: -5, want: -1},
		{difference: -10, want: -2},
		{difference: -100, want: -2},
	}

	for _, tt := range tests {
		got, err := stepAdjustment(steps, tt.difference)
		if err != nil || got != tt.want {
			t.Errorf("stepAdjustment(%g) = %d, %v, want %d", tt.difference, got, err, tt.want)
		}
	}

	if _, err := stepAdjustment(steps[:1], 20); err == nil {
		t.Error("a difference outside every step did not fail")
	}
}

func TestDecodeForm_NestedMembers(t *testing.T) {
	t.Parallel()

	form := url.Values{
		"Action":                                         {"CreateAutoScalingGroup"},
		"AutoScalingGroupName":                           {"web"},
		"MinSize":                                        {"1"},
		"NewInstancesProtectedFromScaleIn":               {"true"},
		"AvailabilityZones.member.2":                     {"us-east-1b"},
		"AvailabilityZones.member.1":                     {"us-east-1a"},
		"Tags.member.1.Key":                              {"env"},
		"Tags.member.1.PropagateAtLaunch":                {"true"},
		"InstanceMaintenancePolicy.MinHealthyPercentage": {"90"},
		"TerminationPolicies":                            {""},
		"Unknown.member.1":                               {"ignored"},
	}

	var req CreateAutoScalingGroupRequest
	if err := decodeForm(form, &req); err != nil {
		t.Fatal(err)
	}

	minSize, protected, healthy := 1, true, 90
	want := CreateAutoScalingGroupRequest{
		AutoScalingGroupName: "web",
		GroupSettings: GroupSettings{
			MinSize:                          &minSize,
			NewInstancesProtectedFromScaleIn: &protected,
			AvailabilityZones:                []string{"us-east-1a", "us-east-1b"},
			TerminationPolicies:              []string{},
			InstanceMaintenancePolicy:        &InstanceMaintenancePolicy{MinHealthyPercentage: &healthy},
		},
		Tags: []Tag{{Key: "env", PropagateAtLaunch: true}},
	}

	if !reflect.DeepEqual(req, want) {
		t.Errorf("decoded %+v, want %+v", req, want)
	}
}

func TestDecodeForm_InvalidValues(t *testing.T) {
	t.Parallel()

	for key, value := range map[string]string{
		"MinSize":                    "one",
		"CapacityRebalance":          "maybe",
		"AvailabilityZones.member.x": "a",
	} {
		var req CreateAutoScalingGroupRequest
		if err := decodeForm(url.Values{key: {value}}, &req); err == nil {
			t.Errorf("%s=%s was accepted", key, value)
		}
	}

	for _, value := range []string{"NaN", "Inf", "-Inf"} {
		var policy PutScalingPolicyRequest
		if err := decodeForm(url.Values{"TargetTrackingConfiguration.TargetValue": {value}}, &policy); err == nil {
			t.Errorf("TargetValue=%s was accepted", value)
		}
	}

	var scheduled PutScheduledActionRequest
	if err := decodeForm(url.Values{"StartTime": {"tomorrow"}}, &scheduled); err == nil {
		t.Error("an invalid timestamp was accepted")
	}
}
