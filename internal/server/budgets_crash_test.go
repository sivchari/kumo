package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sivchari/kumo/internal/service/budgets"
	"github.com/sivchari/kumo/internal/service/iam"
)

const crashBudgetKey = `"AccountId":"000000000000","BudgetName":"b"`

// dyingTarget keeps the snapshot on disk as it is right after the effect, which
// is what a restart would find had kumo died there.
type dyingTarget struct {
	*budgetActionTarget
	dataDir  string
	snapshot []byte
}

func (d *dyingTarget) ApplyAction(ctx context.Context, planned []budgets.Change) ([]budgets.Change, error) {
	changes, err := d.budgetActionTarget.ApplyAction(ctx, planned)

	d.snapshot, _ = os.ReadFile(filepath.Join(d.dataDir, "budgets.json"))

	return changes, err
}

// crashedApproval is an IAM action whose approval kumo did not live to finish.
type crashedApproval struct {
	svc      *budgets.Service
	iam      *iam.MemoryStorage
	policy   string
	actionID string
}

func postBudgets(t *testing.T, svc *budgets.Service, operation, body string) (int, string) {
	t.Helper()

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(body))
	req.Header.Set("X-Amz-Target", svc.TargetPrefix()+"."+operation)

	rec := httptest.NewRecorder()
	svc.DispatchAction(rec, req)

	return rec.Code, rec.Body.String()
}

func callBudgets(t *testing.T, svc *budgets.Service, operation, body string) string {
	t.Helper()

	code, response := postBudgets(t, svc, operation, body)
	if code != http.StatusOK {
		t.Fatalf("%s = %d %s", operation, code, response)
	}

	return response
}

// newBudgetsService returns a service persisting to dataDir, closed when the
// test ends so that no scheduled save outlives the directory.
func newBudgetsService(t *testing.T, dataDir string) *budgets.Service {
	t.Helper()

	svc := budgets.New(budgets.NewMemoryStorage(budgets.WithDataDir(dataDir)))

	t.Cleanup(func() {
		if err := svc.Close(); err != nil {
			t.Errorf("close: %v", err)
		}
	})

	return svc
}

// restartAfterApproval approves an action naming roles and returns it as
// restarted from what was on disk right after the policy was attached.
func restartAfterApproval(t *testing.T, roles ...string) *crashedApproval {
	t.Helper()

	ctx := t.Context()
	iamStorage := iam.NewMemoryStorage()

	policy, err := iamStorage.CreatePolicy(ctx, &iam.CreatePolicyRequest{
		PolicyName: "deny", PolicyDocument: `{"Version":"2012-10-17","Statement":[]}`,
	})
	if err != nil {
		t.Fatalf("CreatePolicy: %v", err)
	}

	for _, role := range roles {
		if _, err := iamStorage.CreateRole(ctx, &iam.CreateRoleRequest{RoleName: role, AssumeRolePolicyDocument: "{}"}); err != nil {
			t.Fatalf("CreateRole(%s): %v", role, err)
		}
	}

	dataDir := t.TempDir()
	before := newBudgetsService(t, dataDir)
	dying := &dyingTarget{budgetActionTarget: &budgetActionTarget{iam: iamStorage}, dataDir: dataDir}
	before.SetActionTarget(dying)

	callBudgets(t, before, "CreateBudget", `{"AccountId":"000000000000","Budget":{"BudgetName":"b","BudgetType":"COST",`+
		`"TimeUnit":"MONTHLY","BudgetLimit":{"Amount":"1","Unit":"USD"}}}`)

	created := callBudgets(t, before, "CreateBudgetAction", `{`+crashBudgetKey+`,"NotificationType":"ACTUAL",`+
		`"ActionType":"APPLY_IAM_POLICY","ActionThreshold":{"ActionThresholdValue":80,"ActionThresholdType":"PERCENTAGE"},`+
		`"ApprovalModel":"MANUAL","ExecutionRoleArn":"arn:aws:iam::000000000000:role/executor",`+
		`"Definition":{"IamActionDefinition":{"PolicyArn":"`+policy.Arn+`","Roles":["`+strings.Join(roles, `","`)+`"]}},`+
		`"Subscribers":[{"SubscriptionType":"EMAIL","Address":"ops@example.com"}]}`)

	_, rest, _ := strings.Cut(created, `"ActionId":"`)
	actionID, _, _ := strings.Cut(rest, `"`)
	crashed := &crashedApproval{svc: before, iam: iamStorage, policy: policy.Arn, actionID: actionID}
	crashed.execute(t, "APPROVE_BUDGET_ACTION")

	restartDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(restartDir, "budgets.json"), dying.snapshot, 0o600); err != nil {
		t.Fatalf("write snapshot: %v", err)
	}

	crashed.svc = newBudgetsService(t, restartDir)
	crashed.svc.SetActionTarget(&budgetActionTarget{iam: iamStorage})

	return crashed
}

func (c *crashedApproval) executionBody(executionType string) string {
	return `{` + crashBudgetKey + `,"ActionId":"` + c.actionID + `","ExecutionType":"` + executionType + `"}`
}

func (c *crashedApproval) execute(t *testing.T, executionType string) {
	t.Helper()

	callBudgets(t, c.svc, "ExecuteBudgetAction", c.executionBody(executionType))
}

func (c *crashedApproval) wantStatus(t *testing.T, status string) {
	t.Helper()

	described := callBudgets(t, c.svc, "DescribeBudgetAction", `{`+crashBudgetKey+`,"ActionId":"`+c.actionID+`"}`)
	if !strings.Contains(described, `"Status":"`+status+`"`) {
		t.Errorf("action = %s, want status %s", described, status)
	}
}

func (c *crashedApproval) wantDetached(t *testing.T, role string) {
	t.Helper()

	attached, err := c.iam.ListAttachedRolePolicies(t.Context(), role)
	if err != nil {
		t.Fatalf("ListAttachedRolePolicies(%s): %v", role, err)
	}

	if len(attached) != 0 {
		t.Errorf("policy still attached to %s: %v", role, attached)
	}
}

func TestBudgetAction_ReversesWhatACrashLeftBehind(t *testing.T) {
	t.Parallel()

	crashed := restartAfterApproval(t, "target")

	crashed.execute(t, "RETRY_BUDGET_ACTION")
	crashed.execute(t, "REVERSE_BUDGET_ACTION")

	crashed.wantDetached(t, "target")
}

// A retry cannot succeed once a target is gone, and a failed execution cannot
// be reversed; removing the target from the definition is the way out.
func TestBudgetAction_RetriesWithoutADeletedTarget(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	crashed := restartAfterApproval(t, "kept", "deleted")

	if err := crashed.iam.DetachRolePolicy(ctx, "deleted", crashed.policy); err != nil {
		t.Fatalf("DetachRolePolicy: %v", err)
	}

	if err := crashed.iam.DeleteRole(ctx, "deleted"); err != nil {
		t.Fatalf("DeleteRole: %v", err)
	}

	crashed.execute(t, "RETRY_BUDGET_ACTION")
	crashed.wantStatus(t, "EXECUTION_FAILURE")

	if code, response := postBudgets(t, crashed.svc, "ExecuteBudgetAction", crashed.executionBody("REVERSE_BUDGET_ACTION")); code != http.StatusBadRequest {
		t.Fatalf("reversing a failed execution = %d %s, want a refusal", code, response)
	}

	callBudgets(t, crashed.svc, "UpdateBudgetAction", `{`+crashBudgetKey+`,"ActionId":"`+crashed.actionID+`",`+
		`"Definition":{"IamActionDefinition":{"PolicyArn":"`+crashed.policy+`","Roles":["kept"]}}}`)

	crashed.execute(t, "RETRY_BUDGET_ACTION")
	crashed.wantStatus(t, "EXECUTION_SUCCESS")

	crashed.execute(t, "REVERSE_BUDGET_ACTION")
	crashed.wantStatus(t, "REVERSE_SUCCESS")
	crashed.wantDetached(t, "kept")
}
