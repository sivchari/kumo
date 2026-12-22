//go:build integration

package integration

import (
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/budgets"
	"github.com/aws/aws-sdk-go-v2/service/budgets/types"
	"github.com/sivchari/golden"
)

func listTestNotifications(t *testing.T, client *budgets.Client, budgetName string) []types.Notification {
	t.Helper()

	out, err := client.DescribeNotificationsForBudget(t.Context(), &budgets.DescribeNotificationsForBudgetInput{
		AccountId:  aws.String(budgetsAccountID),
		BudgetName: aws.String(budgetName),
	})
	if err != nil {
		t.Fatalf("failed to describe notifications: %v", err)
	}

	return out.Notifications
}

func listTestSubscribers(t *testing.T, client *budgets.Client, budgetName string, n *types.Notification) []types.Subscriber {
	t.Helper()

	out, err := client.DescribeSubscribersForNotification(t.Context(), &budgets.DescribeSubscribersForNotificationInput{
		AccountId:    aws.String(budgetsAccountID),
		BudgetName:   aws.String(budgetName),
		Notification: n,
	})
	if err != nil {
		t.Fatalf("failed to describe subscribers: %v", err)
	}

	return out.Subscribers
}

func TestBudgets_Notifications(t *testing.T) {
	client := newBudgetsClient(t)
	ctx := t.Context()
	name := "it-budget-notifications"
	account, budget := aws.String(budgetsAccountID), aws.String(name)

	createTestBudget(t, client, monthlyCostBudget(name))

	create := func(n *types.Notification) error {
		_, err := client.CreateNotification(ctx, &budgets.CreateNotificationInput{
			AccountId:    account,
			BudgetName:   budget,
			Notification: n,
			Subscribers:  []types.Subscriber{emailSubscriber("ops@example.com")},
		})

		return err
	}

	for _, threshold := range []float64{50, 90} {
		if err := create(actualAbove(threshold)); err != nil {
			t.Fatalf("failed to create notification: %v", err)
		}
	}

	golden.New(t).Assert(t.Name()+"_created", listTestNotifications(t, client, name))

	if _, err := client.UpdateNotification(ctx, &budgets.UpdateNotificationInput{
		AccountId:       account,
		BudgetName:      budget,
		OldNotification: actualAbove(50),
		NewNotification: actualAbove(60),
	}); err != nil {
		t.Fatalf("failed to update notification: %v", err)
	}

	forAccount, err := client.DescribeBudgetNotificationsForAccount(ctx, &budgets.DescribeBudgetNotificationsForAccountInput{
		AccountId: account,
	})
	if err != nil {
		t.Fatalf("failed to describe account notifications: %v", err)
	}

	var own []types.BudgetNotificationsForAccount

	for _, entry := range forAccount.BudgetNotificationsForAccount {
		if strings.HasPrefix(aws.ToString(entry.BudgetName), name) {
			own = append(own, entry)
		}
	}

	golden.New(t).Assert(t.Name()+"_account", own)

	duplicateErr := create(actualAbove(90))
	_, missingErr := client.UpdateNotification(ctx, &budgets.UpdateNotificationInput{
		AccountId:       account,
		BudgetName:      budget,
		OldNotification: actualAbove(10),
		NewNotification: actualAbove(20),
	})

	if _, err := client.DeleteNotification(ctx, &budgets.DeleteNotificationInput{
		AccountId:    account,
		BudgetName:   budget,
		Notification: actualAbove(90),
	}); err != nil {
		t.Fatalf("failed to delete notification: %v", err)
	}

	golden.New(t).Assert(t.Name()+"_deleted", listTestNotifications(t, client, name))

	_, deletedErr := client.DeleteNotification(ctx, &budgets.DeleteNotificationInput{
		AccountId:    account,
		BudgetName:   budget,
		Notification: actualAbove(90),
	})

	golden.New(t).Assert(t.Name()+"_errors", []budgetsErrorOutcome{
		budgetsErrorOf(t, "duplicate", duplicateErr),
		budgetsErrorOf(t, "update missing", missingErr),
		budgetsErrorOf(t, "delete missing", deletedErr),
	})
}

func TestBudgets_Subscribers(t *testing.T) {
	client := newBudgetsClient(t)
	ctx := t.Context()
	name := "it-budget-subscribers"
	account, budget := aws.String(budgetsAccountID), aws.String(name)
	notification := actualAbove(80)

	createTestBudget(t, client, monthlyCostBudget(name), types.NotificationWithSubscribers{
		Notification: notification,
		Subscribers:  []types.Subscriber{emailSubscriber("first@example.com")},
	})

	create := func(s types.Subscriber) error {
		_, err := client.CreateSubscriber(ctx, &budgets.CreateSubscriberInput{
			AccountId: account, BudgetName: budget, Notification: notification, Subscriber: &s,
		})

		return err
	}
	remove := func(s types.Subscriber) error {
		_, err := client.DeleteSubscriber(ctx, &budgets.DeleteSubscriberInput{
			AccountId: account, BudgetName: budget, Notification: notification, Subscriber: &s,
		})

		return err
	}
	sns := types.Subscriber{
		SubscriptionType: types.SubscriptionTypeSns,
		Address:          aws.String("arn:aws:sns:us-east-1:000000000000:budget-alerts"),
	}

	if err := create(sns); err != nil {
		t.Fatalf("failed to create subscriber: %v", err)
	}

	old, updated := emailSubscriber("first@example.com"), emailSubscriber("second@example.com")
	if _, err := client.UpdateSubscriber(ctx, &budgets.UpdateSubscriberInput{
		AccountId: account, BudgetName: budget, Notification: notification,
		OldSubscriber: &old, NewSubscriber: &updated,
	}); err != nil {
		t.Fatalf("failed to update subscriber: %v", err)
	}

	golden.New(t).Assert(t.Name()+"_list", listTestSubscribers(t, client, name, notification))

	secondSNS := types.Subscriber{
		SubscriptionType: types.SubscriptionTypeSns,
		Address:          aws.String("arn:aws:sns:us-east-1:000000000000:budget-alerts-2"),
	}
	outcomes := []budgetsErrorOutcome{
		budgetsErrorOf(t, "duplicate", create(updated)),
		budgetsErrorOf(t, "second SNS topic", create(secondSNS)),
		budgetsErrorOf(t, "delete missing", remove(old)),
	}
	golden.New(t).Assert(t.Name()+"_errors", outcomes)

	// Deleting the last subscriber deletes the notification with it.
	for _, s := range []types.Subscriber{sns, updated} {
		if err := remove(s); err != nil {
			t.Fatalf("failed to delete subscriber: %v", err)
		}
	}

	if got := listTestNotifications(t, client, name); len(got) != 0 {
		t.Errorf("notifications after deleting every subscriber = %d, want 0", len(got))
	}
}

func TestBudgets_Tags(t *testing.T) {
	client := newBudgetsClient(t)
	ctx := t.Context()
	name := "it-budget-tags"

	_, err := client.CreateBudget(ctx, &budgets.CreateBudgetInput{
		AccountId:    aws.String(budgetsAccountID),
		Budget:       monthlyCostBudget(name),
		ResourceTags: []types.ResourceTag{{Key: aws.String("team"), Value: aws.String("platform")}},
	})
	if err != nil {
		t.Fatalf("failed to create budget: %v", err)
	}

	t.Cleanup(func() { deleteTestBudget(client, name) })

	arn := aws.String("arn:aws:budgets::" + budgetsAccountID + ":budget/" + name)
	list := func() []types.ResourceTag {
		out, err := client.ListTagsForResource(ctx, &budgets.ListTagsForResourceInput{ResourceARN: arn})
		if err != nil {
			t.Fatalf("failed to list tags: %v", err)
		}

		return out.ResourceTags
	}

	golden.New(t).Assert(t.Name()+"_created", list())

	if _, err := client.TagResource(ctx, &budgets.TagResourceInput{
		ResourceARN: arn,
		ResourceTags: []types.ResourceTag{
			{Key: aws.String("env"), Value: aws.String("test")},
			{Key: aws.String("team"), Value: aws.String("finops")},
		},
	}); err != nil {
		t.Fatalf("failed to tag budget: %v", err)
	}

	golden.New(t).Assert(t.Name()+"_tagged", list())

	if _, err := client.UntagResource(ctx, &budgets.UntagResourceInput{
		ResourceARN:     arn,
		ResourceTagKeys: []string{"team"},
	}); err != nil {
		t.Fatalf("failed to untag budget: %v", err)
	}

	golden.New(t).Assert(t.Name()+"_untagged", list())

	_, missingErr := client.ListTagsForResource(ctx, &budgets.ListTagsForResourceInput{
		ResourceARN: aws.String("arn:aws:budgets::" + budgetsAccountID + ":budget/it-budget-missing"),
	})
	_, arnErr := client.ListTagsForResource(ctx, &budgets.ListTagsForResourceInput{
		ResourceARN: aws.String("arn:aws:s3:::bucket"),
	})
	_, reservedErr := client.TagResource(ctx, &budgets.TagResourceInput{
		ResourceARN:  arn,
		ResourceTags: []types.ResourceTag{{Key: aws.String("aws:team"), Value: aws.String("x")}},
	})

	golden.New(t).Assert(t.Name()+"_errors", []budgetsErrorOutcome{
		budgetsErrorOf(t, "missing budget", missingErr),
		budgetsErrorOf(t, "foreign ARN", arnErr),
		budgetsErrorOf(t, "reserved key", reservedErr),
	})
}
