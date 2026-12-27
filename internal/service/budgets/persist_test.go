package budgets

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const persistedActionID = "00000000-0000-0000-0000-000000000000"

// plannedTarget plans one change and applies it unless applyErr is set.
type plannedTarget struct{ applyErr error }

func (plannedTarget) PlanAction(context.Context, *Action) ([]Change, error) {
	return []Change{{Kind: ChangeEC2Instance, Target: "i-1"}}, nil
}

func (p plannedTarget) ApplyAction(_ context.Context, changes []Change) ([]Change, error) {
	if p.applyErr != nil {
		return nil, p.applyErr
	}

	return changes, nil
}

func (plannedTarget) ReverseAction(context.Context, []Change) ([]Change, error) {
	return nil, nil
}

// executeAndRestart runs the executions on a new action and returns it as a
// restart right after the last one would find it.
func executeAndRestart(t *testing.T, target ActionTarget, executionTypes ...string) *ActionRecord {
	t.Helper()

	dataDir := t.TempDir()
	storage := NewMemoryStorage(WithDataDir(dataDir))
	// Closed only at the end, as the reload below must see what was on disk
	// without it.
	t.Cleanup(func() {
		if err := storage.Close(); err != nil {
			t.Errorf("close: %v", err)
		}
	})

	storage.Budgets["b"] = &BudgetRecord{
		Budget:  &Budget{BudgetName: "b", BudgetType: budgetTypeCost},
		Actions: []*ActionRecord{{Action: &Action{ActionID: persistedActionID, BudgetName: "b", Status: statusStandby}}},
	}

	svc := New(storage)
	svc.SetActionTarget(target)

	for _, executionType := range executionTypes {
		body := `{"AccountId":"000000000000","BudgetName":"b","ActionId":"` + persistedActionID +
			`","ExecutionType":"` + executionType + `"}`
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(body))
		req.Header.Set("X-Amz-Target", targetPrefix+".ExecuteBudgetAction")

		rec := httptest.NewRecorder()
		svc.DispatchAction(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("%s = %d %s", executionType, rec.Code, rec.Body)
		}
	}

	return NewMemoryStorage(WithDataDir(dataDir)).Budgets["b"].Actions[0]
}

// A finished reversal must not be found still running after a crash, with the
// changes it undid on record again.
func TestFinishExecution_PersistsAReversal(t *testing.T) {
	t.Parallel()

	got := executeAndRestart(t, plannedTarget{}, executionApprove, executionReverse)

	if got.Action.Status != statusReverseSuccess || len(got.Applied) != 0 {
		t.Errorf("restarted action = %s with changes %v, want %s with none", got.Action.Status, got.Applied, statusReverseSuccess)
	}
}

// A rolled-back execution changed nothing, which a crash must not turn into
// everything it had planned.
func TestFinishExecution_PersistsARollback(t *testing.T) {
	t.Parallel()

	got := executeAndRestart(t, plannedTarget{applyErr: errors.New("refused")}, executionApprove)

	if got.Action.Status != statusExecutionFailure || len(got.Applied) != 0 {
		t.Errorf("restarted action = %s with changes %v, want %s with none", got.Action.Status, got.Applied, statusExecutionFailure)
	}
}
