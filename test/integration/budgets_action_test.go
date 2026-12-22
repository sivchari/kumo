//go:build integration

package integration

import (
	"context"
	"slices"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/budgets"
	"github.com/aws/aws-sdk-go-v2/service/budgets/types"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/aws/aws-sdk-go-v2/service/iam"
	"github.com/sivchari/golden"
)

const (
	budgetsRoleArn     = "arn:aws:iam::" + budgetsAccountID + ":role/it-budget-action-executor"
	budgetsPolicyArn   = "arn:aws:iam::" + budgetsAccountID + ":policy/it-budget-action-deny"
	budgetsPolicyName  = "it-budget-action-deny"
	budgetsTargetRole  = "it-budget-action-target"
	budgetsAssumeRole  = `{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Principal":{"Service":"budgets.amazonaws.com"},"Action":"sts:AssumeRole"}]}`
	budgetsDenyAllJSON = `{"Version":"2012-10-17","Statement":[{"Effect":"Deny","Action":"ec2:RunInstances","Resource":"*"}]}`
)

// iamActionInput returns a manual action attaching the policy to role.
func iamActionInput(budgetName, role, policyArn string) *budgets.CreateBudgetActionInput {
	return &budgets.CreateBudgetActionInput{
		AccountId:        aws.String(budgetsAccountID),
		BudgetName:       aws.String(budgetName),
		NotificationType: types.NotificationTypeActual,
		ActionType:       types.ActionTypeIam,
		ActionThreshold: &types.ActionThreshold{
			ActionThresholdType:  types.ThresholdTypePercentage,
			ActionThresholdValue: 90,
		},
		ApprovalModel:    types.ApprovalModelManual,
		ExecutionRoleArn: aws.String(budgetsRoleArn),
		Definition: &types.Definition{
			IamActionDefinition: &types.IamActionDefinition{PolicyArn: aws.String(policyArn), Roles: []string{role}},
		},
		Subscribers: []types.Subscriber{emailSubscriber("ops@example.com")},
	}
}

// createTestAction creates a budget action and returns its ID; deleting the
// budget removes it.
func createTestAction(t *testing.T, client *budgets.Client, input *budgets.CreateBudgetActionInput) string {
	t.Helper()

	out, err := client.CreateBudgetAction(t.Context(), input)
	if err != nil {
		t.Fatalf("failed to create budget action: %v", err)
	}

	return aws.ToString(out.ActionId)
}

func executeTestAction(t *testing.T, client *budgets.Client, budgetName, actionID string, execution types.ExecutionType) {
	t.Helper()

	_, err := client.ExecuteBudgetAction(t.Context(), &budgets.ExecuteBudgetActionInput{
		AccountId:     aws.String(budgetsAccountID),
		BudgetName:    aws.String(budgetName),
		ActionId:      aws.String(actionID),
		ExecutionType: execution,
	})
	if err != nil {
		t.Fatalf("failed to execute %s: %v", execution, err)
	}
}

func describeTestAction(t *testing.T, client *budgets.Client, budgetName, actionID string) *types.Action {
	t.Helper()

	out, err := client.DescribeBudgetAction(t.Context(), &budgets.DescribeBudgetActionInput{
		AccountId:  aws.String(budgetsAccountID),
		BudgetName: aws.String(budgetName),
		ActionId:   aws.String(actionID),
	})
	if err != nil {
		t.Fatalf("failed to describe budget action: %v", err)
	}

	return out.Action
}

func actionHistories(t *testing.T, client *budgets.Client, budgetName, actionID string) []types.ActionHistory {
	t.Helper()

	out, err := client.DescribeBudgetActionHistories(t.Context(), &budgets.DescribeBudgetActionHistoriesInput{
		AccountId:  aws.String(budgetsAccountID),
		BudgetName: aws.String(budgetName),
		ActionId:   aws.String(actionID),
	})
	if err != nil {
		t.Fatalf("failed to describe action histories: %v", err)
	}

	return out.ActionHistories
}

// createTestPolicyAndRole creates the policy and the role an IAM budget action
// works on.
func createTestPolicyAndRole(t *testing.T, client *iam.Client) {
	t.Helper()

	ctx := t.Context()

	if _, err := client.CreatePolicy(ctx, &iam.CreatePolicyInput{
		PolicyName:     aws.String(budgetsPolicyName),
		PolicyDocument: aws.String(budgetsDenyAllJSON),
	}); err != nil {
		t.Fatalf("failed to create policy: %v", err)
	}

	t.Cleanup(func() {
		_, _ = client.DeletePolicy(context.Background(), &iam.DeletePolicyInput{PolicyArn: aws.String(budgetsPolicyArn)})
	})

	if _, err := client.CreateRole(ctx, &iam.CreateRoleInput{
		RoleName:                 aws.String(budgetsTargetRole),
		AssumeRolePolicyDocument: aws.String(budgetsAssumeRole),
	}); err != nil {
		t.Fatalf("failed to create role: %v", err)
	}

	t.Cleanup(func() {
		_, _ = client.DetachRolePolicy(context.Background(), &iam.DetachRolePolicyInput{
			RoleName: aws.String(budgetsTargetRole), PolicyArn: aws.String(budgetsPolicyArn),
		})
		_, _ = client.DeleteRole(context.Background(), &iam.DeleteRoleInput{RoleName: aws.String(budgetsTargetRole)})
	})
}

func attachedPolicies(t *testing.T, client *iam.Client) []string {
	t.Helper()

	out, err := client.ListAttachedRolePolicies(t.Context(), &iam.ListAttachedRolePoliciesInput{
		RoleName: aws.String(budgetsTargetRole),
	})
	if err != nil {
		t.Fatalf("failed to list attached role policies: %v", err)
	}

	arns := []string{}
	for _, p := range out.AttachedPolicies {
		arns = append(arns, aws.ToString(p.PolicyArn))
	}

	return arns
}

func actionGolden(t *testing.T) *golden.Golden {
	t.Helper()

	return golden.New(t, golden.WithIgnoreFields("ActionId", "Timestamp", "NextToken", "ResultMetadata"))
}

// TestBudgets_IAMAction runs an IAM action through its whole life and checks
// that executing it attaches the policy and reversing it detaches it.
func TestBudgets_IAMAction(t *testing.T) {
	client := newBudgetsClient(t)
	iamClient := newIAMClient(t)
	ctx := t.Context()
	name := "it-budget-iam-action"

	createTestPolicyAndRole(t, iamClient)
	createTestBudget(t, client, monthlyCostBudget(name))
	actionID := createTestAction(t, client, iamActionInput(name, budgetsTargetRole, budgetsPolicyArn))

	actionGolden(t).Assert(t.Name()+"_created", describeTestAction(t, client, name, actionID))

	updated, err := client.UpdateBudgetAction(ctx, &budgets.UpdateBudgetActionInput{
		AccountId:  aws.String(budgetsAccountID),
		BudgetName: aws.String(name),
		ActionId:   aws.String(actionID),
		ActionThreshold: &types.ActionThreshold{
			ActionThresholdType:  types.ThresholdTypeAbsoluteValue,
			ActionThresholdValue: 50,
		},
	})
	if err != nil {
		t.Fatalf("failed to update action: %v", err)
	}

	actionGolden(t).Assert(t.Name()+"_updated", updated)

	for _, step := range []struct {
		execution types.ExecutionType
		status    types.ActionStatus
		attached  []string
	}{
		{types.ExecutionTypeApproveBudgetAction, types.ActionStatusExecutionSuccess, []string{budgetsPolicyArn}},
		{types.ExecutionTypeReverseBudgetAction, types.ActionStatusReverseSuccess, []string{}},
		{types.ExecutionTypeResetBudgetAction, types.ActionStatusStandby, []string{}},
	} {
		executeTestAction(t, client, name, actionID, step.execution)

		if got := describeTestAction(t, client, name, actionID).Status; got != step.status {
			t.Errorf("status after %s = %s, want %s", step.execution, got, step.status)
		}

		if got := attachedPolicies(t, iamClient); !slices.Equal(got, step.attached) {
			t.Errorf("attached policies after %s = %v, want %v", step.execution, got, step.attached)
		}
	}

	actionGolden(t).Assert(t.Name()+"_histories", actionHistories(t, client, name, actionID))

	forBudget, err := client.DescribeBudgetActionsForBudget(ctx, &budgets.DescribeBudgetActionsForBudgetInput{
		AccountId: aws.String(budgetsAccountID), BudgetName: aws.String(name),
	})
	if err != nil {
		t.Fatalf("failed to describe actions for budget: %v", err)
	}

	actionGolden(t).Assert(t.Name()+"_for_budget", forBudget)

	forAccount, err := client.DescribeBudgetActionsForAccount(ctx, &budgets.DescribeBudgetActionsForAccountInput{
		AccountId: aws.String(budgetsAccountID),
	})
	if err != nil {
		t.Fatalf("failed to describe actions for account: %v", err)
	}

	if !slices.ContainsFunc(forAccount.Actions, func(a types.Action) bool { return aws.ToString(a.ActionId) == actionID }) {
		t.Errorf("actions of the account do not contain %s", actionID)
	}

	actionARN := aws.String("arn:aws:budgets::" + budgetsAccountID + ":budget/" + name + "/action/" + actionID)
	if _, err := client.TagResource(ctx, &budgets.TagResourceInput{
		ResourceARN:  actionARN,
		ResourceTags: []types.ResourceTag{{Key: aws.String("team"), Value: aws.String("platform")}},
	}); err != nil {
		t.Fatalf("failed to tag action: %v", err)
	}

	tags, err := client.ListTagsForResource(ctx, &budgets.ListTagsForResourceInput{ResourceARN: actionARN})
	if err != nil {
		t.Fatalf("failed to list action tags: %v", err)
	}

	actionGolden(t).Assert(t.Name()+"_tags", tags)

	deleted, err := client.DeleteBudgetAction(ctx, &budgets.DeleteBudgetActionInput{
		AccountId: aws.String(budgetsAccountID), BudgetName: aws.String(name), ActionId: aws.String(actionID),
	})
	if err != nil {
		t.Fatalf("failed to delete action: %v", err)
	}

	actionGolden(t).Assert(t.Name()+"_deleted", deleted)

	_, err = client.DescribeBudgetAction(ctx, &budgets.DescribeBudgetActionInput{
		AccountId: aws.String(budgetsAccountID), BudgetName: aws.String(name), ActionId: aws.String(actionID),
	})
	if got := budgetsErrorOf(t, "deleted", err).Code; got != "NotFoundException" {
		t.Errorf("describing a deleted action returned %s, want NotFoundException", got)
	}
}

// TestBudgets_ActionReversal checks that reversing undoes what the execution
// changed, even after the definition was updated, and leaves what was there
// before.
func TestBudgets_ActionReversal(t *testing.T) {
	client := newBudgetsClient(t)
	iamClient := newIAMClient(t)
	ctx := t.Context()
	name := "it-budget-action-reversal"
	preexisting := "it-budget-action-preexisting"

	createTestPolicyAndRole(t, iamClient)

	if _, err := iamClient.CreateRole(ctx, &iam.CreateRoleInput{
		RoleName:                 aws.String(preexisting),
		AssumeRolePolicyDocument: aws.String(budgetsAssumeRole),
	}); err != nil {
		t.Fatalf("failed to create role: %v", err)
	}

	policy, role := aws.String(budgetsPolicyArn), aws.String(preexisting)

	t.Cleanup(func() {
		_, _ = iamClient.DetachRolePolicy(context.Background(), &iam.DetachRolePolicyInput{RoleName: role, PolicyArn: policy})
		_, _ = iamClient.DeleteRole(context.Background(), &iam.DeleteRoleInput{RoleName: role})
	})

	if _, err := iamClient.AttachRolePolicy(ctx, &iam.AttachRolePolicyInput{RoleName: role, PolicyArn: policy}); err != nil {
		t.Fatalf("failed to attach policy: %v", err)
	}

	createTestBudget(t, client, monthlyCostBudget(name))

	input := iamActionInput(name, budgetsTargetRole, budgetsPolicyArn)
	input.Definition.IamActionDefinition.Roles = []string{budgetsTargetRole, preexisting}
	actionID := createTestAction(t, client, input)

	executeTestAction(t, client, name, actionID, types.ExecutionTypeApproveBudgetAction)

	if _, err := client.UpdateBudgetAction(ctx, &budgets.UpdateBudgetActionInput{
		AccountId:  aws.String(budgetsAccountID),
		BudgetName: aws.String(name),
		ActionId:   aws.String(actionID),
		Definition: iamActionInput(name, "it-budget-action-other", budgetsPolicyArn).Definition,
	}); err != nil {
		t.Fatalf("failed to update action: %v", err)
	}

	executeTestAction(t, client, name, actionID, types.ExecutionTypeReverseBudgetAction)

	if got := describeTestAction(t, client, name, actionID).Status; got != types.ActionStatusReverseSuccess {
		t.Errorf("status after reversal = %s, want %s", got, types.ActionStatusReverseSuccess)
	}

	if got := attachedPolicies(t, iamClient); len(got) != 0 {
		t.Errorf("policies the action attached are still there: %v", got)
	}

	kept, err := iamClient.ListAttachedRolePolicies(ctx, &iam.ListAttachedRolePoliciesInput{RoleName: role})
	if err != nil {
		t.Fatalf("failed to list attached role policies: %v", err)
	}

	if len(kept.AttachedPolicies) != 1 {
		t.Errorf("reversal touched the attachment that existed before: %v", kept.AttachedPolicies)
	}
}

// TestBudgets_ActionFailure checks that an action whose effect fails ends in
// EXECUTION_FAILURE and can be retried once the cause is fixed.
func TestBudgets_ActionFailure(t *testing.T) {
	client := newBudgetsClient(t)
	iamClient := newIAMClient(t)
	name := "it-budget-action-failure"

	createTestBudget(t, client, monthlyCostBudget(name))
	actionID := createTestAction(t, client, iamActionInput(name, budgetsTargetRole, budgetsPolicyArn))

	executeTestAction(t, client, name, actionID, types.ExecutionTypeApproveBudgetAction)

	if got := describeTestAction(t, client, name, actionID).Status; got != types.ActionStatusExecutionFailure {
		t.Fatalf("status without the policy = %s, want %s", got, types.ActionStatusExecutionFailure)
	}

	createTestPolicyAndRole(t, iamClient)
	executeTestAction(t, client, name, actionID, types.ExecutionTypeRetryBudgetAction)

	if got := describeTestAction(t, client, name, actionID).Status; got != types.ActionStatusExecutionSuccess {
		t.Errorf("status after retry = %s, want %s", got, types.ActionStatusExecutionSuccess)
	}

	if got := attachedPolicies(t, iamClient); !slices.Equal(got, []string{budgetsPolicyArn}) {
		t.Errorf("attached policies after retry = %v", got)
	}
}

func instanceState(t *testing.T, client *ec2.Client, id string) ec2types.InstanceStateName {
	t.Helper()

	out, err := client.DescribeInstances(t.Context(), &ec2.DescribeInstancesInput{InstanceIds: []string{id}})
	if err != nil {
		t.Fatalf("failed to describe instances: %v", err)
	}

	return out.Reservations[0].Instances[0].State.Name
}

// TestBudgets_SSMAction checks that an SSM action stops the EC2 instances it
// names and that reversing it starts them again.
func TestBudgets_SSMAction(t *testing.T) {
	client := newBudgetsClient(t)
	ec2Client := newEC2Client(t)
	name := "it-budget-ssm-action"

	run, err := ec2Client.RunInstances(t.Context(), &ec2.RunInstancesInput{
		ImageId:      aws.String("ami-12345678"),
		InstanceType: ec2types.InstanceTypeT2Micro,
		MinCount:     aws.Int32(1),
		MaxCount:     aws.Int32(1),
	})
	if err != nil {
		t.Fatalf("failed to run instance: %v", err)
	}

	instanceID := aws.ToString(run.Instances[0].InstanceId)

	t.Cleanup(func() {
		_, _ = ec2Client.TerminateInstances(context.Background(), &ec2.TerminateInstancesInput{InstanceIds: []string{instanceID}})
	})

	createTestBudget(t, client, monthlyCostBudget(name))

	input := iamActionInput(name, budgetsTargetRole, budgetsPolicyArn)
	input.ActionType = types.ActionTypeSsm
	input.Definition = &types.Definition{SsmActionDefinition: &types.SsmActionDefinition{
		ActionSubType: types.ActionSubTypeStopEc2,
		Region:        aws.String(testRegion()),
		InstanceIds:   []string{instanceID},
	}}
	actionID := createTestAction(t, client, input)

	executeTestAction(t, client, name, actionID, types.ExecutionTypeApproveBudgetAction)

	if got := instanceState(t, ec2Client, instanceID); got != ec2types.InstanceStateNameStopped {
		t.Errorf("instance state after approval = %s, want stopped", got)
	}

	executeTestAction(t, client, name, actionID, types.ExecutionTypeReverseBudgetAction)

	if got := instanceState(t, ec2Client, instanceID); got != ec2types.InstanceStateNameRunning {
		t.Errorf("instance state after reversal = %s, want running", got)
	}
}

func TestBudgets_ActionErrors(t *testing.T) {
	client := newBudgetsClient(t)
	ctx := t.Context()
	name := "it-budget-action-errors"

	createTestBudget(t, client, monthlyCostBudget(name))
	actionID := createTestAction(t, client, iamActionInput(name, budgetsTargetRole, budgetsPolicyArn))

	utilization := monthlyCostBudget("it-budget-action-errors-ri")
	utilization.BudgetType = types.BudgetTypeRIUtilization
	utilization.BudgetLimit = nil
	utilization.CostFilters = map[string][]string{"Service": {"Amazon Elastic Compute Cloud - Compute"}}
	createTestBudget(t, client, utilization)

	create := func(mutate func(*budgets.CreateBudgetActionInput)) error {
		input := iamActionInput(name, budgetsTargetRole, budgetsPolicyArn)
		mutate(input)

		_, err := client.CreateBudgetAction(ctx, input)

		return err
	}

	_, reverseErr := client.ExecuteBudgetAction(ctx, &budgets.ExecuteBudgetActionInput{
		AccountId: aws.String(budgetsAccountID), BudgetName: aws.String(name), ActionId: aws.String(actionID),
		ExecutionType: types.ExecutionTypeReverseBudgetAction,
	})
	_, missingErr := client.DescribeBudgetActionHistories(ctx, &budgets.DescribeBudgetActionHistoriesInput{
		AccountId: aws.String(budgetsAccountID), BudgetName: aws.String(name),
		ActionId: aws.String("00000000-0000-0000-0000-000000000000"),
	})

	// A budget that carries an action cannot become a kind without actions.
	reservation := monthlyCostBudget(name)
	reservation.BudgetType = utilization.BudgetType
	reservation.BudgetLimit = nil
	reservation.CostFilters = utilization.CostFilters
	_, retypeErr := client.UpdateBudget(ctx, &budgets.UpdateBudgetInput{
		AccountId: aws.String(budgetsAccountID), NewBudget: reservation,
	})

	golden.New(t).Assert(t.Name(), []budgetsErrorOutcome{
		budgetsErrorOf(t, "retype a budget with actions", retypeErr),
		budgetsErrorOf(t, "missing budget", create(func(in *budgets.CreateBudgetActionInput) {
			in.BudgetName = aws.String("it-budget-missing")
		})),
		budgetsErrorOf(t, "reservation budget", create(func(in *budgets.CreateBudgetActionInput) {
			in.BudgetName = utilization.BudgetName
		})),
		budgetsErrorOf(t, "role of another account", create(func(in *budgets.CreateBudgetActionInput) {
			in.ExecutionRoleArn = aws.String("arn:aws:iam::111111111111:role/it-budget-action-executor")
		})),
		budgetsErrorOf(t, "definition of another type", create(func(in *budgets.CreateBudgetActionInput) {
			in.ActionType = types.ActionTypeScp
		})),
		budgetsErrorOf(t, "reverse before execution", reverseErr),
		budgetsErrorOf(t, "missing action", missingErr),
	})
}
