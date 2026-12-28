//go:build integration

package integration

import (
	"context"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sfn"
	sfntypes "github.com/aws/aws-sdk-go-v2/service/sfn/types"
	"github.com/sivchari/golden"
)

func newSFNClient(t *testing.T) *sfn.Client {
	t.Helper()

	return sfn.NewFromConfig(awsConfig(t), func(o *sfn.Options) {
		o.BaseEndpoint = aws.String(testEndpoint())
	})
}

func TestSFN_CreateAndDescribeStateMachine(t *testing.T) {
	client := newSFNClient(t)
	ctx := t.Context()

	name := "test-state-machine"
	definition := `{
		"Comment": "A simple state machine",
		"StartAt": "Pass",
		"States": {
			"Pass": {
				"Type": "Pass",
				"End": true
			}
		}
	}`
	roleArn := "arn:aws:iam::000000000000:role/test-role"

	// Create state machine.
	createOutput, err := client.CreateStateMachine(ctx, &sfn.CreateStateMachineInput{
		Name:       aws.String(name),
		Definition: aws.String(definition),
		RoleArn:    aws.String(roleArn),
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("StateMachineArn", "CreationDate", "ResultMetadata")).Assert(t.Name()+"_create", createOutput)

	// Describe state machine.
	describeOutput, err := client.DescribeStateMachine(ctx, &sfn.DescribeStateMachineInput{
		StateMachineArn: createOutput.StateMachineArn,
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("StateMachineArn", "CreationDate", "RevisionId", "ResultMetadata")).Assert(t.Name()+"_describe", describeOutput)
}

func TestSFN_StartAndDescribeExecution(t *testing.T) {
	client := newSFNClient(t)
	ctx := t.Context()

	name := "test-execution-state-machine"
	definition := `{"StartAt": "Pass", "States": {"Pass": {"Type": "Pass", "End": true}}}`
	roleArn := "arn:aws:iam::000000000000:role/test-role"

	// Create state machine.
	createOutput, err := client.CreateStateMachine(ctx, &sfn.CreateStateMachineInput{
		Name:       aws.String(name),
		Definition: aws.String(definition),
		RoleArn:    aws.String(roleArn),
	})
	if err != nil {
		t.Fatal(err)
	}

	// Start execution.
	execName := "test-execution"
	input := `{"key": "value"}`

	startOutput, err := client.StartExecution(ctx, &sfn.StartExecutionInput{
		StateMachineArn: createOutput.StateMachineArn,
		Name:            aws.String(execName),
		Input:           aws.String(input),
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ExecutionArn", "StartDate", "ResultMetadata")).Assert(t.Name()+"_start", startOutput)

	// Describe execution. Wait for the terminal state first: even a
	// single-Pass execution can still be RUNNING on a slow runner.
	describeOutput := waitForSFNExecutionTerminal(t, client, *startOutput.ExecutionArn)
	golden.New(t, golden.WithIgnoreFields("ExecutionArn", "StateMachineArn", "StartDate", "StopDate", "ResultMetadata")).Assert(t.Name()+"_describe", describeOutput)
}

func TestSFN_GetExecutionHistory(t *testing.T) {
	client := newSFNClient(t)
	ctx := t.Context()

	name := uniqueName("test-history-state-machine")
	definition := `{"StartAt": "Pass", "States": {"Pass": {"Type": "Pass", "End": true}}}`
	roleArn := "arn:aws:iam::000000000000:role/test-role"

	// Create state machine.
	createOutput, err := client.CreateStateMachine(ctx, &sfn.CreateStateMachineInput{
		Name:       aws.String(name),
		Definition: aws.String(definition),
		RoleArn:    aws.String(roleArn),
	})
	if err != nil {
		t.Fatal(err)
	}

	// Start execution.
	startOutput, err := client.StartExecution(ctx, &sfn.StartExecutionInput{
		StateMachineArn: createOutput.StateMachineArn,
		Name:            aws.String("history-test-execution"),
	})
	if err != nil {
		t.Fatal(err)
	}

	// The execution runs in the background, so its history is complete only once it is over.
	waitForSFNExecutionTerminal(t, client, *startOutput.ExecutionArn)

	// Get execution history.
	historyOutput, err := client.GetExecutionHistory(ctx, &sfn.GetExecutionHistoryInput{
		ExecutionArn: startOutput.ExecutionArn,
		MaxResults:   100,
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("Timestamp", "ResultMetadata")).Assert(t.Name(), historyOutput)
}

func TestSFN_TagOperations(t *testing.T) {
	client := newSFNClient(t)
	ctx := t.Context()

	name := "test-tag-operations"
	definition := `{"StartAt": "Pass", "States": {"Pass": {"Type": "Pass", "End": true}}}`
	roleArn := "arn:aws:iam::000000000000:role/test-role"

	// Create state machine.
	createOutput, err := client.CreateStateMachine(ctx, &sfn.CreateStateMachineInput{
		Name:       aws.String(name),
		Definition: aws.String(definition),
		RoleArn:    aws.String(roleArn),
	})
	if err != nil {
		t.Fatal(err)
	}

	smArn := *createOutput.StateMachineArn

	t.Cleanup(func() {
		_, _ = client.DeleteStateMachine(context.Background(), &sfn.DeleteStateMachineInput{
			StateMachineArn: aws.String(smArn),
		})
	})

	// TagResource: add two tags.
	_, err = client.TagResource(ctx, &sfn.TagResourceInput{
		ResourceArn: aws.String(smArn),
		Tags: []sfntypes.Tag{
			{Key: aws.String("Environment"), Value: aws.String("Test")},
			{Key: aws.String("Project"), Value: aws.String("kumo")},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	// ListTagsForResource: verify tags.
	listOutput, err := client.ListTagsForResource(ctx, &sfn.ListTagsForResourceInput{
		ResourceArn: aws.String(smArn),
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_after_tag", listOutput)

	// UntagResource: remove one tag.
	_, err = client.UntagResource(ctx, &sfn.UntagResourceInput{
		ResourceArn: aws.String(smArn),
		TagKeys:     []string{"Environment"},
	})
	if err != nil {
		t.Fatal(err)
	}

	// ListTagsForResource: verify remaining tag.
	listOutput2, err := client.ListTagsForResource(ctx, &sfn.ListTagsForResourceInput{
		ResourceArn: aws.String(smArn),
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_after_untag", listOutput2)
}

func TestSFN_ActivityCRUD(t *testing.T) {
	client := newSFNClient(t)
	ctx := t.Context()

	name := "test-activity"

	// CreateActivity.
	createOutput, err := client.CreateActivity(ctx, &sfn.CreateActivityInput{
		Name: aws.String(name),
		Tags: []sfntypes.Tag{{Key: aws.String("team"), Value: aws.String("first")}},
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ActivityArn", "CreationDate", "ResultMetadata")).Assert(t.Name()+"_create", createOutput)

	activityArn := *createOutput.ActivityArn

	t.Cleanup(func() {
		_, _ = client.DeleteActivity(context.Background(), &sfn.DeleteActivityInput{
			ActivityArn: aws.String(activityArn),
		})
	})

	// CreateActivity again with the same name: idempotent, same ARN, and the
	// tags of the second request are ignored.
	secondCreateOutput, err := client.CreateActivity(ctx, &sfn.CreateActivityInput{
		Name: aws.String(name),
		Tags: []sfntypes.Tag{{Key: aws.String("team"), Value: aws.String("second")}},
	})
	if err != nil {
		t.Fatal(err)
	}

	if *secondCreateOutput.ActivityArn != activityArn {
		t.Fatalf("CreateActivity is not idempotent: got %q, want %q", *secondCreateOutput.ActivityArn, activityArn)
	}

	tags, err := client.ListTagsForResource(ctx, &sfn.ListTagsForResourceInput{ResourceArn: aws.String(activityArn)})
	if err != nil {
		t.Fatal(err)
	}

	if len(tags.Tags) != 1 || aws.ToString(tags.Tags[0].Value) != "first" {
		t.Errorf("tags of an activity created twice: %+v, want the first", tags.Tags)
	}

	// DescribeActivity.
	describeOutput, err := client.DescribeActivity(ctx, &sfn.DescribeActivityInput{
		ActivityArn: aws.String(activityArn),
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ActivityArn", "CreationDate", "ResultMetadata")).Assert(t.Name()+"_describe", describeOutput)

	// ListActivities.
	listOutput, err := client.ListActivities(ctx, &sfn.ListActivitiesInput{
		MaxResults: 100,
	})
	if err != nil {
		t.Fatal(err)
	}

	found := false

	for _, a := range listOutput.Activities {
		if *a.Name == name {
			found = true

			break
		}
	}

	if !found {
		t.Error("created activity not found in list")
	}

	// DeleteActivity.
	_, err = client.DeleteActivity(ctx, &sfn.DeleteActivityInput{
		ActivityArn: aws.String(activityArn),
	})
	if err != nil {
		t.Fatal(err)
	}

	// Verify deletion.
	_, err = client.DescribeActivity(ctx, &sfn.DescribeActivityInput{
		ActivityArn: aws.String(activityArn),
	})
	if err == nil {
		t.Fatal("expected error for deleted activity")
	}
}

// waitForSFNExecutionTerminal polls DescribeExecution until executionArn
// leaves RUNNING.
func waitForSFNExecutionTerminal(t *testing.T, client *sfn.Client, executionArn string) *sfn.DescribeExecutionOutput {
	t.Helper()

	deadline := time.Now().Add(10 * time.Second)

	for {
		out, err := client.DescribeExecution(context.Background(), &sfn.DescribeExecutionInput{
			ExecutionArn: aws.String(executionArn),
		})
		if err != nil {
			t.Fatalf("DescribeExecution: %v", err)
		}

		if out.Status != sfntypes.ExecutionStatusRunning {
			return out
		}

		if time.Now().After(deadline) {
			t.Fatalf("execution %q did not terminate within the deadline", executionArn)
		}

		time.Sleep(50 * time.Millisecond)
	}
}
