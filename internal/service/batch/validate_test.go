package batch

import (
	"errors"
	"testing"
)

// The SDK of the integration tests refuses a queue without a priority itself,
// so the refusal of kumo is tested on the request.
func TestCreateJobQueueInputValidate_NoPriority(t *testing.T) {
	t.Parallel()

	input := &CreateJobQueueInput{
		JobQueueName:            "queue",
		ComputeEnvironmentOrder: []ComputeEnvironmentOrder{{ComputeEnvironment: "environment"}},
	}

	var refusal *Error
	if err := input.validate(); !errors.As(err, &refusal) || refusal.Message != "priority is required" {
		t.Errorf("validate() = %v, want the priority to be required", err)
	}
}

// What is stored, and so described, is spelled as AWS spells it.
func TestCreateComputeEnvironmentInputValidate_LowerCase(t *testing.T) {
	t.Parallel()

	spot := ofType("fargate_spot")
	input := &spot
	input.ComputeEnvironmentName = "environment"
	input.Type = "managed"
	input.State = "disabled"

	if err := input.validate(); err != nil {
		t.Fatal(err)
	}

	got := []any{input.Type, input.State, input.ComputeResources["type"]}
	want := []any{CETypeManaged, CEStateDisabled, crTypeFargateSpot}

	for i := range want {
		if got[i] != want[i] {
			t.Errorf("value %d = %v, want %v", i, got[i], want[i])
		}
	}
}
