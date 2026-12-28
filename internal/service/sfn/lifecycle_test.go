package sfn

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

const (
	stopInWait          = "Wait"
	stopInRetryInterval = "retry interval"
	stopInActivityTask  = "activity task"
)

// StopExecution is final, and the state it interrupts ends at once rather
// than running on.
func TestStopExecution_EndsTheState(t *testing.T) {
	t.Parallel()

	for _, name := range []string{stopInWait, stopInRetryInterval, stopInActivityTask} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				runStopCase(t, name)
			})
		})
	}
}

// runStopCase stops an execution while it is in the state name stands for.
func runStopCase(t *testing.T, name string) {
	t.Helper()

	ctx := context.Background()
	store, activityArn := newActivityTestStore(t)
	definition := map[string]string{
		stopInWait: singleStateDefinition(`{"Type": "Wait", "Seconds": 60, "End": true}`),
		stopInRetryInterval: activityTaskDefinition(activityArn,
			`"Retry": [{"ErrorEquals": ["E"], "IntervalSeconds": 60}],`),
		stopInActivityTask: activityTaskDefinition(activityArn, ""),
	}[name]
	started := startBubbleExecution(t, store, definition)

	if name == stopInRetryInterval {
		token := pollActivityToken(t, store, activityArn)
		if err := store.SendTaskFailure(ctx, token, "E", ""); err != nil {
			t.Fatalf("SendTaskFailure: %v", err)
		}
	}

	synctest.Wait()

	start := time.Now()

	// The records handed out before are copies.
	before, err := store.DescribeExecution(ctx, started.ExecutionArn)
	if err != nil {
		t.Fatalf("DescribeExecution: %v", err)
	}

	if _, err := store.StopExecution(ctx, started.ExecutionArn, "Operator", "stop"); err != nil {
		t.Fatalf("StopExecution: %v", err)
	}

	store.running.Wait()

	if elapsed := time.Since(start); elapsed != 0 {
		t.Errorf("the state ran on for %v", elapsed)
	}

	after := describeAfterSettle(t, store, started.ExecutionArn)
	if after.Status != ExecutionStatusAborted || after.Error != "Operator" || after.Cause != "stop" {
		t.Errorf("got %s %q %q, want ABORTED Operator stop", after.Status, after.Error, after.Cause)
	}

	if before.Status != ExecutionStatusRunning || started.Status != ExecutionStatusRunning {
		t.Errorf("earlier records changed: %s, %s", before.Status, started.Status)
	}

	if got := countTerminalEvents(t, store, started.ExecutionArn); got != 1 {
		t.Errorf("terminal history events: %d, want 1", got)
	}
}

// pollNow returns the token of a task that is already scheduled, or "".
func pollNow(t *testing.T, store *MemoryStorage, activityArn string) string {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	token, _, err := store.GetActivityTask(ctx, activityArn, "")
	if err != nil {
		t.Fatalf("GetActivityTask: %v", err)
	}

	return token
}

// A task goes to exactly one of the pollers, and a poller that gave up takes none.
func TestGetActivityTask_HandsATaskOutOnce(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		store, activityArn := newActivityTestStore(t)

		if token := pollNow(t, store, activityArn); token != "" {
			t.Fatalf("got task %q before any execution", token)
		}

		tokens := make(chan string)

		for range 2 {
			go func() { tokens <- pollNow(t, store, activityArn) }()
		}

		synctest.Wait()
		startBubbleExecution(t, store, activityTaskDefinition(activityArn, ""))

		first, second := <-tokens, <-tokens
		if (first == "") == (second == "") {
			t.Errorf("waiting pollers got %q and %q, want one task", first, second)
		}

		if token := pollNow(t, store, activityArn); token != "" {
			t.Errorf("a later poll got %q again", token)
		}

		// A task that is scheduled before anyone polls waits in the queue.
		startBubbleExecution(t, store, activityTaskDefinition(activityArn, ""))
		synctest.Wait()

		if token := pollNow(t, store, activityArn); token == "" {
			t.Error("the queued task was not handed out")
		}

		if token := pollNow(t, store, activityArn); token != "" {
			t.Errorf("the queued task was handed out again as %q", token)
		}
	})
}

func TestMap_MaxConcurrency(t *testing.T) {
	t.Parallel()

	for _, field := range []string{`"MaxConcurrency": 1`, `"MaxConcurrencyPath": "$.one"`} {
		t.Run(field, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				store, activityArn := newActivityTestStore(t)
				sm := createExecutionTestStateMachine(t, store, "concurrency", singleStateDefinition(fmt.Sprintf(
					`{"Type": "Map", "ItemsPath": "$.items", %s, "End": true, "ItemProcessor": %s}`,
					field, activityTaskDefinition(activityArn, ""))))

				started, err := store.StartExecution(context.Background(), sm.StateMachineArn, "", `{"items": [1, 2], "one": 1}`, "")
				if err != nil {
					t.Fatalf("StartExecution: %v", err)
				}

				first := pollActivityToken(t, store, activityArn)

				if token := pollNow(t, store, activityArn); token != "" {
					t.Fatal("the second item started beside the first")
				}

				if err := store.SendTaskSuccess(context.Background(), first, `{}`); err != nil {
					t.Fatalf("SendTaskSuccess: %v", err)
				}

				if err := store.SendTaskSuccess(context.Background(), pollActivityToken(t, store, activityArn), `{}`); err != nil {
					t.Fatalf("SendTaskSuccess: %v", err)
				}

				awaitExecutionTerminal(t, store, started.ExecutionArn)
			})
		})
	}
}

// The wait is part of the server's time to stop, in which docker stop gives it
// ten seconds.
func TestStopExecutions_GivesUpAfterASecond(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		s := NewMemoryStorage()
		s.running.Add(1)

		start := time.Now()

		s.stopExecutions()

		if elapsed := time.Since(start); elapsed != time.Second {
			t.Errorf("gave up after %s, want 1s", elapsed)
		}

		s.running.Done()
		synctest.Wait()
	})
}

const injectedPanic = "injected panic"

// panickingTaskState calls a service, which panics with the panicTransport.
const panickingTaskState = `{"Type": "Task", "Resource": "arn:aws:states:::sqs:sendMessage",
	"Parameters": {"QueueUrl": "q", "MessageBody": "m"}, "End": true}`

// panicTransport stands in for a bug in the code that runs a state.
type panicTransport struct{}

func (panicTransport) RoundTrip(*http.Request) (*http.Response, error) {
	panic(injectedPanic)
}

// A panic fails its execution, wherever the state runs, and stops the states
// beside it. It neither counts as a tolerated item nor ends the process.
func TestExecutionPanic(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		store, activityArn := newActivityTestStore(t)
		store.engine.client = &http.Client{Transport: panicTransport{}}

		// The Wait lets the other branch hand out its token before the panic.
		parallel := fmt.Sprintf(`{"Type": "Parallel", "End": true, "Branches": [%s,
			{"StartAt": "W", "States": {"W": {"Type": "Wait", "Seconds": 1, "Next": "A"}, "A": %s}}]}`,
			activityTaskDefinition(activityArn, ""), panickingTaskState)
		sm := createExecutionTestStateMachine(t, store, "panic-map", singleStateDefinition(fmt.Sprintf(
			`{"Type": "Map", "ItemsPath": "$.items", "ToleratedFailurePercentage": 100, "End": true,
			"ItemProcessor": {"ProcessorConfig": {"Mode": "DISTRIBUTED", "ExecutionType": "STANDARD"},
				"StartAt": "A", "States": {"A": %s}}}`, parallel)))

		exec, err := store.StartExecution(context.Background(), sm.StateMachineArn, "", `{"items": [1]}`, "")
		if err != nil {
			t.Fatalf("StartExecution: %v", err)
		}

		token := pollActivityToken(t, store, activityArn)
		failed := awaitExecutionTerminal(t, store, exec.ExecutionArn)

		if failed.Status != ExecutionStatusFailed || !strings.Contains(failed.Cause, injectedPanic) {
			t.Fatalf("got %s %q, want FAILED naming the panic", failed.Status, failed.Cause)
		}

		assertTokenClosed(t, store, token)

		runs, _, err := store.ListMapRuns(context.Background(), exec.ExecutionArn, 0, "")
		if err != nil || len(runs) != 1 || runs[0].Status != mapRunStatusFailed {
			t.Errorf("Map Runs: %+v, %v, want one FAILED", runs, err)
		}
	})
}

// What the API reports is there after a restart, and an execution that was
// running is still RUNNING and can be stopped.
func TestMemoryStorage_Restart(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	dir := t.TempDir()
	store := NewMemoryStorage(WithDataDir(dir))

	activity, err := store.CreateActivity(ctx, "kept", []Tag{{Key: "k", Value: "v"}})
	if err != nil {
		t.Fatalf("CreateActivity: %v", err)
	}

	mapped := createExecutionTestStateMachine(t, store, "mapped", singleStateDefinition(
		`{"Type": "Map", "End": true, "ItemProcessor": {
			"ProcessorConfig": {"Mode": "DISTRIBUTED", "ExecutionType": "STANDARD"},
			"StartAt": "A", "States": {"A": {"Type": "Succeed"}}}}`))
	finished := startAndAwaitSuccess(t, store, mapped.StateMachineArn, `[1]`)

	held := createExecutionTestStateMachine(t, store, "held", activityTaskDefinition(activity.ActivityArn, ""))

	running, err := store.StartExecution(ctx, held.StateMachineArn, "held", `{}`, "")
	if err != nil {
		t.Fatalf("StartExecution: %v", err)
	}

	pollActivityToken(t, store, activity.ActivityArn)

	before := snapshot(t, store, mapped.StateMachineArn, activity.ActivityArn, finished.ExecutionArn, running.ExecutionArn)

	done, err := store.executionDone(running.ExecutionArn)
	if err != nil {
		t.Fatalf("executionDone: %v", err)
	}

	if err := store.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	select {
	case <-done:
	default:
		t.Error("the execution is still running after Close")
	}

	restored := NewMemoryStorage(WithDataDir(dir))

	t.Cleanup(func() { _ = restored.Close() })

	after := snapshot(t, restored, mapped.StateMachineArn, activity.ActivityArn, finished.ExecutionArn, running.ExecutionArn)
	if after != before {
		t.Errorf("after a restart:\n%s\nbefore:\n%s", after, before)
	}

	assertStopAddsOneEvent(t, restored, running.ExecutionArn)
}

// assertStopAddsOneEvent checks that stopping the execution continues its
// history.
func assertStopAddsOneEvent(t *testing.T, store *MemoryStorage, executionArn string) {
	t.Helper()

	ctx := context.Background()

	kept, _, err := store.GetExecutionHistory(ctx, executionArn, 0, "", false)
	if err != nil {
		t.Fatalf("GetExecutionHistory: %v", err)
	}

	if _, err := store.StopExecution(ctx, executionArn, "", ""); err != nil {
		t.Fatalf("StopExecution: %v", err)
	}

	events, _, err := store.GetExecutionHistory(ctx, executionArn, 0, "", false)
	if err != nil || len(events) != len(kept)+1 {
		t.Fatalf("history after stopping: %d events, %v, want %d", len(events), err, len(kept)+1)
	}

	if last := events[len(kept)]; last.ID != int64(len(events)) || last.PreviousEventID != int64(len(kept)) {
		t.Errorf("the stop event is %d after %d, want %d after %d", last.ID, last.PreviousEventID, len(events), len(kept))
	}
}

// A loop of states that never block ends at the quota of history events.
func TestExecution_HistoryQuota(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		store := NewMemoryStorage()
		started := startBubbleExecution(t, store, `{"StartAt": "A", "States": {
			"A": {"Type": "Pass", "Next": "B"}, "B": {"Type": "Pass", "Next": "A"}}}`)

		exec := awaitExecutionTerminal(t, store, started.ExecutionArn)
		if exec.Status != ExecutionStatusFailed || exec.Error != errorStatesRuntime {
			t.Errorf("got %s %q, want FAILED %s", exec.Status, exec.Error, errorStatesRuntime)
		}

		events, _, err := store.GetExecutionHistory(context.Background(), started.ExecutionArn, 1, "", true)
		if err != nil || len(events) != 1 || events[0].ID != maxHistoryEvents {
			t.Errorf("last event: %+v, %v, want the id %d", events, err, maxHistoryEvents)
		}
	})
}

// What a caller does to a resource it got leaves the stored one alone.
func TestMemoryStorage_ReturnsCopies(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	store := NewMemoryStorage()

	const kept = "resource"

	request := &CreateStateMachineRequest{Name: kept, Definition: singleStateDefinition(`{"Type": "Succeed"}`)}
	machine := func() (*StateMachine, error) { return store.CreateStateMachine(ctx, request) }
	activity := func() (*Activity, error) { return store.CreateActivity(ctx, kept, nil) }

	created, err := machine()
	if err != nil {
		t.Fatalf("CreateStateMachine: %v", err)
	}

	worker, err := activity()
	if err != nil {
		t.Fatalf("CreateActivity: %v", err)
	}

	// Each returns the name field of what the call answers.
	machineName := func(sm *StateMachine, err error) (*string, error) { return &sm.Name, err }
	activityName := func(a *Activity, err error) (*string, error) { return &a.Name, err }

	for name, get := range map[string]func() (*string, error){
		"CreateStateMachine":        func() (*string, error) { return machineName(created, nil) },
		"CreateStateMachine, again": func() (*string, error) { return machineName(machine()) },
		"DescribeStateMachine": func() (*string, error) {
			return machineName(store.DescribeStateMachine(ctx, created.StateMachineArn))
		},
		"a listed state machine": func() (*string, error) {
			listed, _, err := store.ListStateMachines(ctx, 0, "")

			return &listed[0].Name, err
		},
		"CreateActivity":        func() (*string, error) { return activityName(worker, nil) },
		"CreateActivity, again": func() (*string, error) { return activityName(activity()) },
		"DescribeActivity": func() (*string, error) {
			return activityName(store.DescribeActivity(ctx, worker.ActivityArn))
		},
		"a listed activity": func() (*string, error) {
			listed, _, err := store.ListActivities(ctx, 0, "")

			return &listed[0].Name, err
		},
	} {
		got, err := get()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}

		*got = "changed"

		sm, smErr := store.DescribeStateMachine(ctx, created.StateMachineArn)
		a, aErr := store.DescribeActivity(ctx, worker.ActivityArn)

		if smErr != nil || aErr != nil || sm.Name != kept || a.Name != kept {
			t.Fatalf("after changing what %s returned: %+v %v, %+v %v", name, sm, smErr, a, aErr)
		}
	}
}

// snapshot is what the API reports about the resources, as JSON.
func snapshot(t *testing.T, store *MemoryStorage, machine, activity string, executions ...string) string {
	t.Helper()

	ctx := context.Background()
	report := []any{}
	add := func(v any, err error) {
		if err != nil {
			t.Fatal(err)
		}

		report = append(report, v)
	}

	add(store.DescribeStateMachine(ctx, machine))
	add(store.DescribeActivity(ctx, activity))
	add(store.ListTagsForResource(ctx, activity))

	for _, arn := range executions {
		add(store.DescribeExecution(ctx, arn))

		events, _, err := store.GetExecutionHistory(ctx, arn, 0, "", false)
		add(events, err)

		runs, _, err := store.ListMapRuns(ctx, arn, 0, "")
		add(runs, err)
	}

	encoded, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}

	return string(encoded)
}
