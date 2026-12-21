package sfn

import (
	"context"
	"encoding/json"
	"testing"
)

type historyIDs struct {
	id, previous int64
}

func historyIDsOf(t *testing.T, store *MemoryStorage, executionArn string) []historyIDs {
	t.Helper()

	events, _, err := store.GetExecutionHistory(context.Background(), executionArn, 0, "", false)
	if err != nil {
		t.Fatalf("GetExecutionHistory: %v", err)
	}

	ids := make([]historyIDs, len(events))
	for i, e := range events {
		ids[i] = historyIDs{id: e.ID, previous: e.PreviousEventID}
	}

	return ids
}

func assertHistoryIDs(t *testing.T, got, want []historyIDs) {
	t.Helper()

	if len(got) != len(want) {
		t.Fatalf("history ids = %+v, want %+v", got, want)
	}

	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("history ids = %+v, want %+v", got, want)
		}
	}
}

// TestHistoryEventIDsArePerExecution verifies that every execution numbers its
// history events from one, whatever ran before it on the same storage.
func TestHistoryEventIDsArePerExecution(t *testing.T) {
	t.Parallel()

	store := NewMemoryStorage()
	sm := createExecutionTestStateMachine(t, store, "history-ids", `{"StartAt": "Pass", "States": {"Pass": {"Type": "Pass", "End": true}}}`)

	want := []historyIDs{{id: 1, previous: 0}, {id: 2, previous: 1}}

	for range 3 {
		exec := startAndAwaitSuccess(t, store, sm.StateMachineArn, `{}`)

		assertHistoryIDs(t, historyIDsOf(t, store, exec.ExecutionArn), want)
	}
}

// TestHistoryEventIDsContinueAfterRestore verifies that an event appended to a
// restored execution continues that execution's numbering.
func TestHistoryEventIDsContinueAfterRestore(t *testing.T) {
	t.Parallel()

	const executionArn = "arn:aws:states:us-east-1:000000000000:execution:restored:run"

	store := NewMemoryStorage()
	store.Executions[executionArn] = &ExecutionData{
		Execution: &Execution{ExecutionArn: executionArn, Status: ExecutionStatusRunning},
		History:   []*HistoryEvent{{ID: 1, Type: HistoryEventTypeExecutionStarted}},
	}

	data, err := json.Marshal(store)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}

	restored := NewMemoryStorage()
	if err := json.Unmarshal(data, restored); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}

	if _, err := restored.StopExecution(context.Background(), executionArn, "", ""); err != nil {
		t.Fatalf("StopExecution: %v", err)
	}

	assertHistoryIDs(t, historyIDsOf(t, restored, executionArn), []historyIDs{{id: 1, previous: 0}, {id: 2, previous: 1}})
}
