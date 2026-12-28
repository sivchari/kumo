package sfn

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/uuid"
)

// bubbleAwaitLimit bounds awaitExecutionTerminal in virtual time so a stuck
// execution fails the test instead of spinning the fake clock forever.
const bubbleAwaitLimit = time.Hour

func createExecutionTestStateMachine(t *testing.T, store *MemoryStorage, name, definition string) *StateMachine {
	t.Helper()

	sm, err := store.CreateStateMachine(context.Background(), &CreateStateMachineRequest{
		Name:       name,
		Definition: definition,
		RoleArn:    "arn:aws:iam::000000000000:role/sfn-test",
	})
	if err != nil {
		t.Fatalf("CreateStateMachine: %v", err)
	}

	return sm
}

// singleStateDefinition builds a state machine of one state.
func singleStateDefinition(state string) string {
	return fmt.Sprintf(`{"StartAt": "A", "States": {"A": %s}}`, state)
}

// startAndAwaitSuccess runs an execution to its end, which must be SUCCEEDED.
func startAndAwaitSuccess(t *testing.T, store *MemoryStorage, stateMachineArn, input string) *Execution {
	t.Helper()

	ctx := context.Background()

	started, err := store.StartExecution(ctx, stateMachineArn, "", input, "")
	if err != nil {
		t.Fatalf("StartExecution: %v", err)
	}

	done, err := store.executionDone(started.ExecutionArn)
	if err != nil {
		t.Fatalf("executionDone: %v", err)
	}

	<-done

	exec, err := store.DescribeExecution(ctx, started.ExecutionArn)
	if err != nil {
		t.Fatalf("DescribeExecution: %v", err)
	}

	if exec.Status != ExecutionStatusSucceeded {
		t.Fatalf("got %s (%s: %s), want SUCCEEDED", exec.Status, exec.Error, exec.Cause)
	}

	return exec
}

func countTerminalEvents(t *testing.T, store *MemoryStorage, executionArn string) int {
	t.Helper()

	events, _, err := store.GetExecutionHistory(context.Background(), executionArn, 0, "", false)
	if err != nil {
		t.Fatalf("GetExecutionHistory: %v", err)
	}

	terminal := []HistoryEventType{
		HistoryEventTypeExecutionSucceeded, HistoryEventTypeExecutionFailed, HistoryEventTypeExecutionAborted,
	}
	count := 0

	for _, ev := range events {
		if slices.Contains(terminal, ev.Type) {
			count++
		}
	}

	return count
}

func assertTokenClosed(t *testing.T, store *MemoryStorage, token string) {
	t.Helper()

	err := store.SendTaskSuccess(context.Background(), token, `{}`)

	var svcErr *ServiceError
	if !errors.As(err, &svcErr) || svcErr.Code != tokenErrTimedOut {
		t.Errorf("SendTaskSuccess: got %v, want %s", err, tokenErrTimedOut)
	}
}

// The helpers below must be called from inside a synctest bubble: they rely
// on its virtual clock, and executions started there run their goroutine in
// the same bubble.

// newActivityTestStore creates a storage with one registered activity whose
// long poll outlasts every virtual wait the synctest tests schedule.
func newActivityTestStore(t *testing.T) (store *MemoryStorage, activityArn string) {
	t.Helper()

	store = NewMemoryStorage()
	store.engine.activityPollTimeout = bubbleAwaitLimit
	// A bubble cannot end while executions still wait for a worker.
	t.Cleanup(store.stopExecutions)

	activity, err := store.CreateActivity(context.Background(), "synctest-activity", nil)
	if err != nil {
		t.Fatalf("CreateActivity: %v", err)
	}

	return store, activity.ActivityArn
}

// activityTaskDefinition builds a one-state machine whose Task runs on the
// activity, with taskFields (e.g. `"HeartbeatSeconds": 10,`) spliced in.
func activityTaskDefinition(activityArn, taskFields string) string {
	return singleStateDefinition(fmt.Sprintf(`{"Type": "Task", "Resource": %q, %s "End": true}`, activityArn, taskFields))
}

// startBubbleExecution creates a state machine and starts an execution of
// it with an empty JSON object as input.
func startBubbleExecution(t *testing.T, store *MemoryStorage, definition string) *Execution {
	t.Helper()

	sm := createExecutionTestStateMachine(t, store, uuid.NewString(), definition)

	started, err := store.StartExecution(context.Background(), sm.StateMachineArn, "", `{}`, "")
	if err != nil {
		t.Fatalf("StartExecution: %v", err)
	}

	return started
}

// pollActivityToken blocks until a task is scheduled on activityArn and
// returns its task token.
func pollActivityToken(t *testing.T, store *MemoryStorage, activityArn string) string {
	t.Helper()

	token, _, err := store.GetActivityTask(context.Background(), activityArn, "")
	if err != nil {
		t.Fatalf("GetActivityTask: %v", err)
	}

	if token == "" {
		t.Fatal("GetActivityTask returned no task token")
	}

	return token
}

// describeAfterSettle returns the execution's state once every goroutine in
// the bubble has blocked, so effects of timers that already fired are visible.
func describeAfterSettle(t *testing.T, store *MemoryStorage, executionArn string) *Execution {
	t.Helper()

	synctest.Wait()

	exec, err := store.DescribeExecution(context.Background(), executionArn)
	if err != nil {
		t.Fatalf("DescribeExecution: %v", err)
	}

	return exec
}

// awaitExecutionTerminal advances the virtual clock until the execution
// leaves RUNNING.
func awaitExecutionTerminal(t *testing.T, store *MemoryStorage, executionArn string) *Execution {
	t.Helper()

	deadline := time.Now().Add(bubbleAwaitLimit)

	for {
		exec := describeAfterSettle(t, store, executionArn)
		if exec.Status != ExecutionStatusRunning {
			return exec
		}

		if !time.Now().Before(deadline) {
			t.Fatalf("execution still RUNNING after %s of virtual time", bubbleAwaitLimit)
		}

		time.Sleep(time.Second)
	}
}

// executionElapsed returns the virtual time between an execution's start and stop.
func executionElapsed(t *testing.T, exec *Execution) time.Duration {
	t.Helper()

	if exec.StopDate == nil {
		t.Fatalf("execution %q has no StopDate (status %s)", exec.ExecutionArn, exec.Status)
	}

	return exec.StopDate.Sub(exec.StartDate)
}
