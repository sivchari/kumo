package budgets

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// heldTarget blocks in ApplyAction until it is released.
type heldTarget struct {
	started chan struct{}
	release chan struct{}
}

func (h *heldTarget) PlanAction(context.Context, *Action) ([]Change, error) {
	close(h.started)
	<-h.release

	return nil, nil
}

func (h *heldTarget) ApplyAction(context.Context, []Change) ([]Change, error) {
	return nil, nil
}

func (h *heldTarget) ReverseAction(context.Context, []Change) ([]Change, error) {
	return nil, nil
}

// While an execution runs, the action cannot be changed, removed or executed
// again. Executions finish within their request, so only concurrent requests
// can see this.
func TestExecuteBudgetAction_LocksTheAction(t *testing.T) {
	t.Parallel()

	storage := NewMemoryStorage()
	storage.Budgets["b"] = &BudgetRecord{
		Budget: &Budget{BudgetName: "b", BudgetType: budgetTypeCost},
		Actions: []*ActionRecord{{Action: &Action{
			ActionID: "00000000-0000-0000-0000-000000000000", BudgetName: "b", Status: statusStandby,
		}}},
	}

	target := &heldTarget{started: make(chan struct{}), release: make(chan struct{})}
	svc := New(storage)
	svc.SetActionTarget(target)

	call := func(operation, extra string) *httptest.ResponseRecorder {
		body := `{"AccountId":"000000000000","BudgetName":"b","ActionId":"00000000-0000-0000-0000-000000000000"` + extra + `}`
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(body))
		req.Header.Set("X-Amz-Target", targetPrefix+"."+operation)

		rec := httptest.NewRecorder()
		svc.DispatchAction(rec, req)

		return rec
	}

	const approve = `,"ExecutionType":"APPROVE_BUDGET_ACTION"`

	done := make(chan int)

	go func() { done <- call("ExecuteBudgetAction", approve).Code }()

	<-target.started

	for _, operation := range []struct{ name, extra string }{
		{"UpdateBudgetAction", `,"ApprovalModel":"AUTOMATIC"`},
		{"DeleteBudgetAction", ""},
		{"ExecuteBudgetAction", approve},
	} {
		rec := call(operation.name, operation.extra)

		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), errResourceLocked) {
			t.Errorf("%s during an execution = %d %s, want %s", operation.name, rec.Code, rec.Body, errResourceLocked)
		}
	}

	close(target.release)

	if code := <-done; code != http.StatusOK {
		t.Errorf("held execution = %d, want %d", code, http.StatusOK)
	}
}
