//go:build integration

package integration

import (
	"context"
	"errors"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	"github.com/aws/aws-sdk-go-v2/service/sfn"
	sfntypes "github.com/aws/aws-sdk-go-v2/service/sfn/types"
	"github.com/sivchari/golden"
)

func TestSFN_StopExecution(t *testing.T) {
	client := newSFNClient(t)
	waiting := createSFNStateMachine(t, client,
		`{"StartAt": "W", "States": {"W": {"Type": "Wait", "Seconds": 300, "End": true}}}`)
	arn := startSFNExecution(t, client, waiting, `{"n": 1}`)

	stop := func(executionArn, name string) {
		out, err := client.StopExecution(t.Context(), &sfn.StopExecutionInput{
			ExecutionArn: aws.String(executionArn), Error: aws.String(name), Cause: aws.String("by hand"),
		})
		if err != nil || out.StopDate == nil {
			t.Fatalf("StopExecution: %v", err)
		}
	}

	// history tells each event's place, type and what it carries.
	history := func(executionArn string) []map[string]any {
		out, err := client.GetExecutionHistory(t.Context(), &sfn.GetExecutionHistoryInput{
			ExecutionArn: aws.String(executionArn),
		})
		if err != nil {
			t.Fatal(err)
		}

		events := make([]map[string]any, len(out.Events))
		for i, e := range out.Events {
			events[i] = map[string]any{"id": e.Id, "previous": e.PreviousEventId, "type": e.Type}

			if d := e.ExecutionStartedEventDetails; d != nil {
				events[i]["input"], events[i]["roleArn"] = aws.ToString(d.Input), aws.ToString(d.RoleArn)
			}

			if d := e.ExecutionAbortedEventDetails; d != nil {
				events[i]["aborted"] = []string{aws.ToString(d.Error), aws.ToString(d.Cause)}
			}

			if d := e.ExecutionFailedEventDetails; d != nil {
				events[i]["failed"] = []string{aws.ToString(d.Error), aws.ToString(d.Cause)}
			}
		}

		return events
	}

	stop(arn, "Ops.Stop")
	stop(arn, "Ops.Again")

	running := startSFNExecution(t, client, waiting, `{"n": 2}`)
	t.Cleanup(func() {
		_, _ = client.StopExecution(context.Background(), &sfn.StopExecutionInput{ExecutionArn: aws.String(running)})
	})

	for status, want := range map[sfntypes.ExecutionStatus]string{
		sfntypes.ExecutionStatusAborted: arn, sfntypes.ExecutionStatusRunning: running,
	} {
		out, err := client.ListExecutions(t.Context(), &sfn.ListExecutionsInput{
			StateMachineArn: aws.String(waiting), StatusFilter: status,
		})
		if err != nil || len(out.Executions) != 1 || aws.ToString(out.Executions[0].ExecutionArn) != want {
			t.Errorf("ListExecutions with %s: %v, want only %s", status, err, want)
		}
	}

	succeeded := startSFNExecution(t, client, createSFNStateMachine(t, client,
		`{"StartAt": "S", "States": {"S": {"Type": "Succeed"}}}`), `{}`)
	awaitSFNResult(t, client, succeeded)
	stop(succeeded, "Ops.Late")

	failed := startSFNExecution(t, client, createSFNStateMachine(t, client,
		`{"StartAt": "F", "States": {"F": {"Type": "Fail", "Error": "Boom", "Cause": "c"}}}`), `{}`)
	awaitSFNResult(t, client, failed)

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), map[string]any{
		"stopped":              awaitSFNResult(t, client, arn),
		"stopped history":      history(arn),
		"succeeded after stop": awaitSFNResult(t, client, succeeded),
		"failed history":       history(failed),
	})
}

func TestSFN_Errors(t *testing.T) {
	client := newSFNClient(t)
	ctx := t.Context()
	definition := `{"StartAt": "W", "States": {"W": {"Type": "Wait", "Seconds": 300, "End": true}}}`
	name := uniqueName("sfn-errors")
	machine := createPagingStateMachine(t, client, name, definition)
	missing := "arn:aws:states:us-east-1:000000000000:stateMachine:sfn-missing"
	missingExecution := "arn:aws:states:us-east-1:000000000000:execution:sfn-missing:none"

	start := func(stateMachineArn, execution, input string) error {
		_, err := client.StartExecution(ctx, &sfn.StartExecutionInput{
			StateMachineArn: aws.String(stateMachineArn), Name: aws.String(execution), Input: aws.String(input),
		})

		return err
	}
	if err := start(machine, "taken", `{}`); err != nil {
		t.Fatal(err)
	}

	calls := map[string]func() error{
		"CreateStateMachine with a taken name": func() error {
			_, err := client.CreateStateMachine(ctx, &sfn.CreateStateMachineInput{
				Name: aws.String(name), RoleArn: aws.String(sfnPagingRole),
				Definition: aws.String(`{"StartAt": "S", "States": {"S": {"Type": "Succeed"}}}`),
			})

			return err
		},
		"CreateStateMachine with a definition that is not JSON": func() error {
			_, err := client.CreateStateMachine(ctx, &sfn.CreateStateMachineInput{
				Name: aws.String(uniqueName("sfn-broken")), RoleArn: aws.String(sfnPagingRole),
				Definition: aws.String(`{nope`),
			})

			return err
		},
		"StartExecution with a taken name":    func() error { return start(machine, "taken", `{"other": 1}`) },
		"StartExecution of a missing machine": func() error { return start(missing, "n", `{}`) },
		"DescribeStateMachine of a missing one": func() error {
			_, err := client.DescribeStateMachine(ctx, &sfn.DescribeStateMachineInput{StateMachineArn: &missing})

			return err
		},
		"DescribeExecution of a missing one": func() error {
			_, err := client.DescribeExecution(ctx, &sfn.DescribeExecutionInput{ExecutionArn: &missingExecution})

			return err
		},
		"DescribeActivity of a missing one": func() error {
			_, err := client.DescribeActivity(ctx, &sfn.DescribeActivityInput{ActivityArn: &missing})

			return err
		},
		"GetActivityTask of a missing activity": func() error {
			_, err := client.GetActivityTask(ctx, &sfn.GetActivityTaskInput{ActivityArn: &missing})

			return err
		},
		"DescribeMapRun of a missing one": func() error {
			_, err := client.DescribeMapRun(ctx, &sfn.DescribeMapRunInput{MapRunArn: &missing})

			return err
		},
		"ListMapRuns of a missing execution": func() error {
			_, err := client.ListMapRuns(ctx, &sfn.ListMapRunsInput{ExecutionArn: &missingExecution})

			return err
		},
		"ListStateMachines over the page limit": func() error {
			_, err := client.ListStateMachines(ctx, &sfn.ListStateMachinesInput{MaxResults: 1001})

			return err
		},
		"ListActivities over the page limit": func() error {
			_, err := client.ListActivities(ctx, &sfn.ListActivitiesInput{MaxResults: 1001})

			return err
		},
		"ListExecutions over the page limit": func() error {
			_, err := client.ListExecutions(ctx, &sfn.ListExecutionsInput{StateMachineArn: &machine, MaxResults: 1001})

			return err
		},
		"GetExecutionHistory over the page limit": func() error {
			_, err := client.GetExecutionHistory(ctx, &sfn.GetExecutionHistoryInput{
				ExecutionArn: &missingExecution, MaxResults: 1001,
			})

			return err
		},
		"ListMapRuns over the page limit": func() error {
			_, err := client.ListMapRuns(ctx, &sfn.ListMapRunsInput{ExecutionArn: &missingExecution, MaxResults: 1001})

			return err
		},
	}

	codes := make(map[string]string, len(calls))
	for call, do := range calls {
		err := do()
		codes[call] = apiErrorOf(t, err)["Code"]

		// A client error: the SDK must not take it for a failure to retry.
		var response *awshttp.ResponseError
		if !errors.As(err, &response) || response.HTTPStatusCode() < 400 || response.HTTPStatusCode() >= 500 {
			t.Errorf("%s: got %v, want a 4xx status", call, err)
		}
	}

	golden.New(t).Assert(t.Name(), codes)
}

func TestSFN_StateMachineConfiguration(t *testing.T) {
	client := newSFNClient(t)
	ctx := t.Context()
	name := uniqueName("sfn-config")
	input := &sfn.CreateStateMachineInput{
		Name: aws.String(name), RoleArn: aws.String(sfnPagingRole), Type: sfntypes.StateMachineTypeExpress,
		Definition:           aws.String(`{"StartAt": "S", "States": {"S": {"Type": "Succeed"}}}`),
		LoggingConfiguration: &sfntypes.LoggingConfiguration{Level: sfntypes.LogLevelAll},
		TracingConfiguration: &sfntypes.TracingConfiguration{Enabled: true},
		Tags:                 []sfntypes.Tag{{Key: aws.String("team"), Value: aws.String("a")}},
	}

	created, err := client.CreateStateMachine(ctx, input)
	if err != nil {
		t.Fatal(err)
	}

	tags := func() []sfntypes.Tag {
		out, err := client.ListTagsForResource(ctx, &sfn.ListTagsForResourceInput{ResourceArn: created.StateMachineArn})
		if err != nil {
			t.Fatal(err)
		}

		return out.Tags
	}

	described, err := client.DescribeStateMachine(ctx, &sfn.DescribeStateMachineInput{
		StateMachineArn: created.StateMachineArn,
	})
	if err != nil {
		t.Fatal(err)
	}

	_, err = client.TagResource(ctx, &sfn.TagResourceInput{
		ResourceArn: created.StateMachineArn, Tags: []sfntypes.Tag{{Key: aws.String("env"), Value: aws.String("b")}},
	})
	if err != nil {
		t.Fatal(err)
	}

	got := map[string]any{
		"type": described.Type, "logging": described.LoggingConfiguration,
		"tracing": described.TracingConfiguration, "tags after another TagResource": tags(),
	}

	// A state machine that takes the name of a deleted one has none of its tags.
	_, err = client.DeleteStateMachine(ctx, &sfn.DeleteStateMachineInput{StateMachineArn: created.StateMachineArn})
	if err != nil {
		t.Fatal(err)
	}

	_, err = client.DescribeStateMachine(ctx, &sfn.DescribeStateMachineInput{StateMachineArn: created.StateMachineArn})
	got["after DeleteStateMachine"] = apiErrorOf(t, err)["Code"]

	input.Tags = nil
	input.Type = sfntypes.StateMachineTypeStandard

	if _, err := client.CreateStateMachine(ctx, input); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteStateMachine(t.Context(), &sfn.DeleteStateMachineInput{StateMachineArn: created.StateMachineArn})
	})

	got["tags of the new one"] = len(tags())

	execution, err := client.StartExecution(ctx, &sfn.StartExecutionInput{
		StateMachineArn: created.StateMachineArn, TraceHeader: aws.String("Root=1-abc"),
	})
	if err != nil {
		t.Fatal(err)
	}

	got["trace header"] = aws.ToString(waitForSFNExecutionTerminal(t, client, aws.ToString(execution.ExecutionArn)).TraceHeader)

	golden.New(t).Assert(t.Name(), got)
}

func TestSFN_ValidateStateMachineDefinition(t *testing.T) {
	client := newSFNClient(t)
	broken := `{"StartAt": "A", "States": {
		"A": {"Type": "Pass", "Next": "Nowhere"},
		"B": {"Type": "Task", "End": true}}}`
	warned := `{"StartAt": "A", "States": {"A": {"Type": "Succeed"}, "B": {"Type": "Succeed"}}}`

	validate := func(in sfn.ValidateStateMachineDefinitionInput) map[string]any {
		out, err := client.ValidateStateMachineDefinition(t.Context(), &in)
		if err != nil {
			t.Fatal(err)
		}

		diagnostics := make([]string, len(out.Diagnostics))
		for i, d := range out.Diagnostics {
			if aws.ToString(d.Message) == "" {
				t.Errorf("diagnostic %d has no message", i)
			}

			diagnostics[i] = string(d.Severity) + " " + aws.ToString(d.Code) + " " + aws.ToString(d.Location)
		}

		return map[string]any{
			"result": out.Result, "truncated": aws.ToBool(out.Truncated), "diagnostics": diagnostics,
		}
	}

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), map[string]any{
		"errors":              validate(sfn.ValidateStateMachineDefinitionInput{Definition: &broken}),
		"first error only":    validate(sfn.ValidateStateMachineDefinitionInput{Definition: &broken, MaxResults: 1}),
		"warnings by default": validate(sfn.ValidateStateMachineDefinitionInput{Definition: &warned}),
		"warnings asked for": validate(sfn.ValidateStateMachineDefinitionInput{
			Definition: &warned, Severity: sfntypes.ValidateStateMachineDefinitionSeverityWarning,
		}),
	})
}
