package sfn

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
)

const injectedPanic = "injected panic"

// panickingTaskState calls a service, which panics with the panicTransport.
const panickingTaskState = `{"Type": "Task", "Resource": "arn:aws:states:::sqs:sendMessage",
	"Parameters": {"QueueUrl": "q", "MessageBody": "m"}, "End": true}`

// panicTransport stands in for a bug in the code that runs a state: every
// request panics. It hands the request body to seen first, when set.
type panicTransport struct{ seen func(body []byte) }

func (p panicTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if p.seen != nil {
		var body json.RawMessage
		if err := json.NewDecoder(req.Body).Decode(&body); err == nil {
			p.seen(body)
		}
	}

	panic(injectedPanic)
}

func newPanickingStore(transport panicTransport, opts ...Option) *MemoryStorage {
	store := NewMemoryStorage(opts...)
	store.engine.client = &http.Client{Transport: transport}

	return store
}

// singleStateDefinition builds a state machine of one state.
func singleStateDefinition(state string) string {
	return fmt.Sprintf(`{"StartAt": "A", "States": {"A": %s}}`, state)
}

func assertFailedByPanic(t *testing.T, store *MemoryStorage, exec *Execution) {
	t.Helper()

	if exec.Status != ExecutionStatusFailed || exec.Error != errorStatesRuntime || !strings.Contains(exec.Cause, injectedPanic) {
		t.Fatalf("got %s %q: %q, want FAILED %s naming the panic", exec.Status, exec.Error, exec.Cause, errorStatesRuntime)
	}

	events, _, err := store.GetExecutionHistory(context.Background(), exec.ExecutionArn, 0, "", true)
	if err != nil {
		t.Fatalf("GetExecutionHistory: %v", err)
	}

	if events[0].Type != HistoryEventTypeExecutionFailed || countTerminalEvents(t, store, exec.ExecutionArn) != 1 {
		t.Errorf("last event %s, want a single ExecutionFailed", events[0].Type)
	}
}

func TestExecutionPanic_FailsTheExecution(t *testing.T) {
	t.Parallel()

	catchAll := strings.Replace(panickingTaskState, `"End": true`,
		`"Retry": [{"ErrorEquals": ["States.ALL"]}], "Catch": [{"ErrorEquals": ["States.ALL"], "Next": "B"}], "End": true`, 1)
	branch := singleStateDefinition(panickingTaskState)
	parallel := fmt.Sprintf(`{"Type": "Parallel", "Branches": [%s, %s], "End": true}`, branch, branch)

	tests := map[string]string{
		"task": singleStateDefinition(panickingTaskState),
		"task with Retry and Catch": fmt.Sprintf(
			`{"StartAt": "A", "States": {"A": %s, "B": {"Type": "Succeed"}}}`, catchAll),
		"parallel branches": singleStateDefinition(parallel),
		"parallel inside a map": singleStateDefinition(fmt.Sprintf(
			`{"Type": "Map", "ItemsPath": "$.items", "MaxConcurrency": 1, "ItemProcessor": %s, "End": true}`,
			singleStateDefinition(parallel))),
	}

	for name, definition := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				store := newPanickingStore(panicTransport{})
				sm := createExecutionTestStateMachine(t, store, "panic", definition)

				started, err := store.StartExecution(context.Background(), sm.StateMachineArn, "", `{"items": [1, 2, 3]}`, "")
				if err != nil {
					t.Fatalf("StartExecution: %v", err)
				}

				assertFailedByPanic(t, store, awaitExecutionTerminal(t, store, started.ExecutionArn))
			})
		})
	}
}

// A tolerated failure threshold must not count a panic as a failed item.
func TestExecutionPanic_FailsTheMapRun(t *testing.T) {
	t.Parallel()

	definition := singleStateDefinition(fmt.Sprintf(`{"Type": "Map", "ItemsPath": "$.items",
		"ToleratedFailurePercentage": 100, "End": true,
		"ItemProcessor": {"ProcessorConfig": {"Mode": "DISTRIBUTED"}, "StartAt": "A", "States": {"A": %s}}}`,
		panickingTaskState))

	synctest.Test(t, func(t *testing.T) {
		store := newPanickingStore(panicTransport{})
		sm := createExecutionTestStateMachine(t, store, "panic-map-run", definition)

		started, err := store.StartExecution(context.Background(), sm.StateMachineArn, "", `{"items": [1, 2]}`, "")
		if err != nil {
			t.Fatalf("StartExecution: %v", err)
		}

		assertFailedByPanic(t, store, awaitExecutionTerminal(t, store, started.ExecutionArn))

		runs, _, err := store.ListMapRuns(context.Background(), started.ExecutionArn, 0, "")
		if err != nil {
			t.Fatalf("ListMapRuns: %v", err)
		}

		if len(runs) != 1 || runs[0].Status != mapRunStatusFailed || runs[0].StopDate == nil {
			t.Errorf("got Map Runs %+v, want one stopped as FAILED", runs)
		}
	})
}

// A branch waiting for a worker is canceled, so that its token is closed.
func TestExecutionPanic_ReleasesASiblingsTaskToken(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		store := newPanickingStore(panicTransport{})

		activity, err := store.CreateActivity(context.Background(), "sibling", nil)
		if err != nil {
			t.Fatalf("CreateActivity: %v", err)
		}

		// The Wait lets the other branch hand out its token before the panic.
		definition := singleStateDefinition(fmt.Sprintf(`{"Type": "Parallel", "End": true, "Branches": [%s,
			{"StartAt": "W", "States": {"W": {"Type": "Wait", "Seconds": 1, "Next": "A"}, "A": %s}}]}`,
			activityTaskDefinition(activity.ActivityArn, ""), panickingTaskState))
		started := startBubbleExecution(t, store, definition)
		token := pollActivityToken(t, store, activity.ActivityArn)

		assertFailedByPanic(t, store, awaitExecutionTerminal(t, store, started.ExecutionArn))
		assertTokenClosed(t, store, token)
	})
}

// A callback task that panics while it calls its service closes its token.
func TestExecutionPanic_ReleasesItsTaskToken(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		var token string

		store := newPanickingStore(panicTransport{seen: func(body []byte) {
			var message struct {
				MessageBody string
			}
			if err := json.Unmarshal(body, &message); err != nil {
				t.Errorf("unmarshal request: %v", err)
			}

			token = message.MessageBody
		}})
		started := startBubbleExecution(t, store, singleStateDefinition(`{"Type": "Task", "End": true,
			"Resource": "arn:aws:states:::sqs:sendMessage.waitForTaskToken",
			"Parameters": {"QueueUrl": "q", "MessageBody.$": "$$.Task.Token"}}`))

		assertFailedByPanic(t, store, awaitExecutionTerminal(t, store, started.ExecutionArn))
		assertTokenClosed(t, store, token)
	})
}

func assertTokenClosed(t *testing.T, store *MemoryStorage, token string) {
	t.Helper()

	err := store.SendTaskSuccess(context.Background(), token, `{}`)

	var svcErr *ServiceError
	if !errors.As(err, &svcErr) || svcErr.Code != tokenErrTimedOut {
		t.Errorf("SendTaskSuccess: got %v, want %s", err, tokenErrTimedOut)
	}
}

// The other executions go on, waiters wake up and the failure is persisted.
// It runs outside synctest: saving starts a goroutine that never returns.
func TestExecutionPanic_LeavesTheRestRunning(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	dir := t.TempDir()
	store := newPanickingStore(panicTransport{}, WithDataDir(dir))

	activity, err := store.CreateActivity(ctx, "beside", nil)
	if err != nil {
		t.Fatalf("CreateActivity: %v", err)
	}

	other := startBubbleExecution(t, store, activityTaskDefinition(activity.ActivityArn, ""))
	token := pollActivityToken(t, store, activity.ActivityArn)

	sm := createExecutionTestStateMachine(t, store, "panic-beside", singleStateDefinition(panickingTaskState))

	started, err := store.StartExecution(ctx, sm.StateMachineArn, "", `{}`, "")
	if err != nil {
		t.Fatalf("StartExecution: %v", err)
	}

	awaitDone(t, store, started.ExecutionArn)

	if err := store.SendTaskSuccess(ctx, token, `{}`); err != nil {
		t.Fatalf("SendTaskSuccess: %v", err)
	}

	awaitDone(t, store, other.ExecutionArn)

	if exec, err := store.DescribeExecution(ctx, other.ExecutionArn); err != nil || exec.Status != ExecutionStatusSucceeded {
		t.Errorf("other execution: got %+v, %v, want SUCCEEDED", exec, err)
	}

	if err := store.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	restored := NewMemoryStorage(WithDataDir(dir))

	exec, err := restored.DescribeExecution(ctx, started.ExecutionArn)
	if err != nil {
		t.Fatalf("DescribeExecution after restart: %v", err)
	}

	assertFailedByPanic(t, restored, exec)
}

// awaitDone blocks until the execution leaves RUNNING.
func awaitDone(t *testing.T, store *MemoryStorage, executionArn string) {
	t.Helper()

	done, err := store.executionDone(executionArn)
	if err != nil {
		t.Fatalf("executionDone: %v", err)
	}

	<-done
}
