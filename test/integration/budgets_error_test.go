//go:build integration

package integration

import (
	"slices"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/budgets"
	"github.com/aws/aws-sdk-go-v2/service/budgets/types"
	"github.com/sivchari/golden"
)

// TestBudgets_LookupErrors covers the refusals of the operations that read,
// change or remove what belongs to a budget.
func TestBudgets_LookupErrors(t *testing.T) {
	client := newBudgetsClient(t)
	ctx := t.Context()
	name := "it-budget-lookup-errors"
	account, budget := aws.String(budgetsAccountID), aws.String(name)
	missingBudget := aws.String("it-budget-missing")
	missingAction := aws.String("00000000-0000-0000-0000-000000000000")
	badToken := aws.String("not-a-token")
	subscriber := emailSubscriber("ops@example.com")

	createTestBudget(t, client, monthlyCostBudget(name), types.NotificationWithSubscribers{
		Notification: actualAbove(80),
		Subscribers:  []types.Subscriber{subscriber},
	})
	actionID := createTestAction(t, client, iamActionInput(name, budgetsTargetRole, budgetsPolicyArn))

	_, updateMissing := client.UpdateBudgetAction(ctx, &budgets.UpdateBudgetActionInput{
		AccountId: account, BudgetName: budget, ActionId: missingAction, ApprovalModel: types.ApprovalModelAuto,
	})
	_, updateRole := client.UpdateBudgetAction(ctx, &budgets.UpdateBudgetActionInput{
		AccountId: account, BudgetName: budget, ActionId: aws.String(actionID),
		ExecutionRoleArn: aws.String("arn:aws:iam::111111111111:role/it-budget-action-executor"),
	})
	_, deleteMissing := client.DeleteBudgetAction(ctx, &budgets.DeleteBudgetActionInput{
		AccountId: account, BudgetName: budget, ActionId: missingAction,
	})
	_, forBudgetMissing := client.DescribeBudgetActionsForBudget(ctx, &budgets.DescribeBudgetActionsForBudgetInput{
		AccountId: account, BudgetName: missingBudget,
	})
	_, forAccountToken := client.DescribeBudgetActionsForAccount(ctx, &budgets.DescribeBudgetActionsForAccountInput{
		AccountId: account, NextToken: badToken,
	})
	_, notificationsMissing := client.DescribeNotificationsForBudget(ctx, &budgets.DescribeNotificationsForBudgetInput{
		AccountId: account, BudgetName: missingBudget,
	})
	_, accountNotificationsToken := client.DescribeBudgetNotificationsForAccount(ctx, &budgets.DescribeBudgetNotificationsForAccountInput{
		AccountId: account, NextToken: badToken,
	})
	_, subscribersMissing := client.DescribeSubscribersForNotification(ctx, &budgets.DescribeSubscribersForNotificationInput{
		AccountId: account, BudgetName: budget, Notification: actualAbove(10),
	})
	other := emailSubscriber("nobody@example.com")
	_, updateSubscriberMissing := client.UpdateSubscriber(ctx, &budgets.UpdateSubscriberInput{
		AccountId: account, BudgetName: budget, Notification: actualAbove(80),
		OldSubscriber: &other, NewSubscriber: &subscriber,
	})
	_, untagMissing := client.UntagResource(ctx, &budgets.UntagResourceInput{
		ResourceARN:     aws.String("arn:aws:budgets::" + budgetsAccountID + ":budget/it-budget-missing"),
		ResourceTagKeys: []string{"team"},
	})

	golden.New(t).Assert(t.Name(), []budgetsErrorOutcome{
		budgetsErrorOf(t, "UpdateBudgetAction missing action", updateMissing),
		budgetsErrorOf(t, "UpdateBudgetAction role of another account", updateRole),
		budgetsErrorOf(t, "DeleteBudgetAction missing action", deleteMissing),
		budgetsErrorOf(t, "DescribeBudgetActionsForBudget missing budget", forBudgetMissing),
		budgetsErrorOf(t, "DescribeBudgetActionsForAccount token", forAccountToken),
		budgetsErrorOf(t, "DescribeNotificationsForBudget missing budget", notificationsMissing),
		budgetsErrorOf(t, "DescribeBudgetNotificationsForAccount token", accountNotificationsToken),
		budgetsErrorOf(t, "DescribeSubscribersForNotification missing notification", subscribersMissing),
		budgetsErrorOf(t, "UpdateSubscriber missing subscriber", updateSubscriberMissing),
		budgetsErrorOf(t, "UntagResource missing budget", untagMissing),
	})
}

func TestBudgets_ActionsForAccount(t *testing.T) {
	client := newBudgetsClient(t)
	name := "it-budget-account-actions"

	createTestBudget(t, client, monthlyCostBudget(name))
	createTestAction(t, client, iamActionInput(name, budgetsTargetRole, budgetsPolicyArn))

	out, err := client.DescribeBudgetActionsForAccount(t.Context(), &budgets.DescribeBudgetActionsForAccountInput{
		AccountId: aws.String(budgetsAccountID),
	})
	if err != nil {
		t.Fatalf("failed to describe actions for account: %v", err)
	}

	own := slices.DeleteFunc(out.Actions, func(a types.Action) bool { return aws.ToString(a.BudgetName) != name })
	actionGolden(t).Assert(t.Name(), own)
}

// TestBudgets_ActionPartialFailure checks that a failure on one role leaves no
// policy attached to the others.
func TestBudgets_ActionPartialFailure(t *testing.T) {
	client := newBudgetsClient(t)
	iamClient := newIAMClient(t)
	ctx := t.Context()
	name := "it-budget-action-partial"

	createTestPolicyAndRole(t, iamClient)
	createTestBudget(t, client, monthlyCostBudget(name))

	input := iamActionInput(name, budgetsTargetRole, budgetsPolicyArn)
	input.Definition.IamActionDefinition.Roles = []string{budgetsTargetRole, "it-budget-action-missing"}
	actionID := createTestAction(t, client, input)

	executeTestAction(t, client, name, actionID, types.ExecutionTypeApproveBudgetAction)

	if got := describeTestAction(t, client, name, actionID).Status; got != types.ActionStatusExecutionFailure {
		t.Errorf("status = %s, want %s", got, types.ActionStatusExecutionFailure)
	}

	if got := attachedPolicies(t, iamClient); len(got) != 0 {
		t.Errorf("policies left attached after the failure: %v", got)
	}

	// Histories are listed newest first.
	latest := actionHistories(t, client, name, actionID)[0].ActionHistoryDetails

	if message := aws.ToString(latest.Message); !strings.Contains(message, "it-budget-action-missing") {
		t.Errorf("history message %q does not name the role that failed", message)
	}

	_, err := client.ExecuteBudgetAction(ctx, &budgets.ExecuteBudgetActionInput{
		AccountId: aws.String(budgetsAccountID), BudgetName: aws.String(name), ActionId: aws.String(actionID),
		ExecutionType: types.ExecutionTypeReverseBudgetAction,
	})
	golden.New(t).Assert(t.Name(), budgetsErrorOf(t, "reverse after a failed execution", err))
}
