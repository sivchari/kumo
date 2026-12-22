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

func callBudgets(t *testing.T, svc *budgets.Service, operation, body string) string {
	t.Helper()

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(body))
	req.Header.Set("X-Amz-Target", svc.TargetPrefix()+"."+operation)

	rec := httptest.NewRecorder()
	svc.DispatchAction(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("%s = %d %s", operation, rec.Code, rec.Body)
	}

	return rec.Body.String()
}

func TestBudgetAction_ReversesWhatACrashLeftBehind(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	iamStorage := iam.NewMemoryStorage()

	policy, err := iamStorage.CreatePolicy(ctx, &iam.CreatePolicyRequest{
		PolicyName: "deny", PolicyDocument: `{"Version":"2012-10-17","Statement":[]}`,
	})
	if err != nil {
		t.Fatalf("CreatePolicy: %v", err)
	}

	if _, err := iamStorage.CreateRole(ctx, &iam.CreateRoleRequest{RoleName: "target", AssumeRolePolicyDocument: "{}"}); err != nil {
		t.Fatalf("CreateRole: %v", err)
	}

	dataDir := t.TempDir()
	before := budgets.New(budgets.NewMemoryStorage(budgets.WithDataDir(dataDir)))
	dying := &dyingTarget{budgetActionTarget: &budgetActionTarget{iam: iamStorage}, dataDir: dataDir}
	before.SetActionTarget(dying)

	const key = `"AccountId":"000000000000","BudgetName":"b"`

	callBudgets(t, before, "CreateBudget", `{"AccountId":"000000000000","Budget":{"BudgetName":"b","BudgetType":"COST",`+
		`"TimeUnit":"MONTHLY","BudgetLimit":{"Amount":"1","Unit":"USD"}}}`)

	created := callBudgets(t, before, "CreateBudgetAction", `{`+key+`,"NotificationType":"ACTUAL","ActionType":"APPLY_IAM_POLICY",`+
		`"ActionThreshold":{"ActionThresholdValue":80,"ActionThresholdType":"PERCENTAGE"},"ApprovalModel":"MANUAL",`+
		`"ExecutionRoleArn":"arn:aws:iam::000000000000:role/executor",`+
		`"Definition":{"IamActionDefinition":{"PolicyArn":"`+policy.Arn+`","Roles":["target"]}},`+
		`"Subscribers":[{"SubscriptionType":"EMAIL","Address":"ops@example.com"}]}`)

	_, rest, _ := strings.Cut(created, `"ActionId":"`)
	actionID, _, _ := strings.Cut(rest, `"`)
	execute := func(svc *budgets.Service, executionType string) {
		callBudgets(t, svc, "ExecuteBudgetAction", `{`+key+`,"ActionId":"`+actionID+`","ExecutionType":"`+executionType+`"}`)
	}

	execute(before, "APPROVE_BUDGET_ACTION")

	restartDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(restartDir, "budgets.json"), dying.snapshot, 0o600); err != nil {
		t.Fatalf("write snapshot: %v", err)
	}

	after := budgets.New(budgets.NewMemoryStorage(budgets.WithDataDir(restartDir)))
	after.SetActionTarget(&budgetActionTarget{iam: iamStorage})

	execute(after, "RETRY_BUDGET_ACTION")
	execute(after, "REVERSE_BUDGET_ACTION")

	attached, err := iamStorage.ListAttachedRolePolicies(ctx, "target")
	if err != nil {
		t.Fatalf("ListAttachedRolePolicies: %v", err)
	}

	if len(attached) != 0 {
		t.Errorf("policy still attached after reversing: %v", attached)
	}
}
