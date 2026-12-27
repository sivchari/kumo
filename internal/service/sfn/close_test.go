package sfn

import (
	"fmt"
	"testing"
)

// The snapshot keeps a stopped execution as it was: a shutdown does not fail it.
func TestMemoryStorage_CloseStopsRunningExecutions(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	dataDir := t.TempDir()
	store := NewMemoryStorage(WithDataDir(dataDir))

	activity, err := store.CreateActivity(ctx, "held", nil)
	if err != nil {
		t.Fatalf("CreateActivity: %v", err)
	}

	machine, err := store.CreateStateMachine(ctx, &CreateStateMachineRequest{
		Name:       "held",
		Definition: fmt.Sprintf(`{"StartAt":"Hold","States":{"Hold":{"Type":"Task","Resource":%q,"End":true}}}`, activity.ActivityArn),
		RoleArn:    "arn:aws:iam::000000000000:role/held",
	})
	if err != nil {
		t.Fatalf("CreateStateMachine: %v", err)
	}

	execution, err := store.StartExecution(ctx, machine.StateMachineArn, "held", "{}", "")
	if err != nil {
		t.Fatalf("StartExecution: %v", err)
	}

	// The task is handed out once the execution waits for its result.
	token, _, err := store.GetActivityTask(ctx, activity.ActivityArn, "")
	if err != nil || token == "" {
		t.Fatalf("GetActivityTask = %q, %v, want a task", token, err)
	}

	done, err := store.executionDone(execution.ExecutionArn)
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

	saved, err := NewMemoryStorage(WithDataDir(dataDir)).DescribeExecution(ctx, execution.ExecutionArn)
	if err != nil {
		t.Fatalf("DescribeExecution: %v", err)
	}

	if saved.Status != ExecutionStatusRunning {
		t.Errorf("saved status = %s, want %s", saved.Status, ExecutionStatusRunning)
	}
}
