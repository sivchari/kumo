//go:build integration

package integration

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/budgets"
	"github.com/aws/aws-sdk-go-v2/service/budgets/types"
	"github.com/aws/smithy-go"
	"github.com/sivchari/golden"
)

const budgetsAccountID = "000000000000"

func newBudgetsClient(t *testing.T) *budgets.Client {
	t.Helper()

	return budgets.NewFromConfig(awsConfig(t), func(o *budgets.Options) {
		o.BaseEndpoint = aws.String(testEndpoint())
	})
}

// budgetsErrorOutcome is the code and message of a failed Budgets call,
// recorded in goldens.
type budgetsErrorOutcome struct {
	Name    string
	Code    string
	Message string
}

// budgetsErrorOf returns the outcome of err, which must be a Budgets API error.
func budgetsErrorOf(t *testing.T, name string, err error) budgetsErrorOutcome {
	t.Helper()

	var apiErr smithy.APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("%s: expected an API error, got %v", name, err)
	}

	return budgetsErrorOutcome{Name: name, Code: apiErr.ErrorCode(), Message: apiErr.ErrorMessage()}
}

// budgetStartDate is the fixed start of the test budgets, so that goldens do
// not depend on the current date.
func budgetStartDate() *time.Time {
	return aws.Time(time.Date(2024, time.January, 1, 0, 0, 0, 0, time.UTC))
}

// monthlyCostBudget returns a monthly cost budget of 100 USD.
func monthlyCostBudget(name string) *types.Budget {
	return &types.Budget{
		BudgetName:  aws.String(name),
		BudgetType:  types.BudgetTypeCost,
		TimeUnit:    types.TimeUnitMonthly,
		BudgetLimit: &types.Spend{Amount: aws.String("100"), Unit: aws.String("USD")},
		TimePeriod:  &types.TimePeriod{Start: budgetStartDate()},
	}
}

func actualAbove(threshold float64) *types.Notification {
	return &types.Notification{
		NotificationType:   types.NotificationTypeActual,
		ComparisonOperator: types.ComparisonOperatorGreaterThan,
		Threshold:          threshold,
		ThresholdType:      types.ThresholdTypePercentage,
	}
}

func emailSubscriber(address string) types.Subscriber {
	return types.Subscriber{SubscriptionType: types.SubscriptionTypeEmail, Address: aws.String(address)}
}

// createTestBudget creates a budget and deletes it when the test ends.
func createTestBudget(t *testing.T, client *budgets.Client, budget *types.Budget, nws ...types.NotificationWithSubscribers) {
	t.Helper()

	_, err := client.CreateBudget(t.Context(), &budgets.CreateBudgetInput{
		AccountId:                    aws.String(budgetsAccountID),
		Budget:                       budget,
		NotificationsWithSubscribers: nws,
	})
	if err != nil {
		t.Fatalf("failed to create budget: %v", err)
	}

	t.Cleanup(func() { deleteTestBudget(client, aws.ToString(budget.BudgetName)) })
}

// deleteTestBudget removes a budget a test created; a budget the test already
// deleted is not an error worth reporting.
func deleteTestBudget(client *budgets.Client, name string) {
	_, _ = client.DeleteBudget(context.Background(), &budgets.DeleteBudgetInput{
		AccountId:  aws.String(budgetsAccountID),
		BudgetName: aws.String(name),
	})
}

func describeTestBudget(t *testing.T, client *budgets.Client, name string) *types.Budget {
	t.Helper()

	out, err := client.DescribeBudget(t.Context(), &budgets.DescribeBudgetInput{
		AccountId:  aws.String(budgetsAccountID),
		BudgetName: aws.String(name),
	})
	if err != nil {
		t.Fatalf("failed to describe budget %s: %v", name, err)
	}

	return out.Budget
}

// listTestBudgets pages through DescribeBudgets and returns the budgets whose
// name starts with prefix.
func listTestBudgets(t *testing.T, client *budgets.Client, prefix string, pageSize int32) []types.Budget {
	t.Helper()

	var found []types.Budget

	paginator := budgets.NewDescribeBudgetsPaginator(client, &budgets.DescribeBudgetsInput{
		AccountId:  aws.String(budgetsAccountID),
		MaxResults: aws.Int32(pageSize),
	})

	for paginator.HasMorePages() {
		page, err := paginator.NextPage(t.Context())
		if err != nil {
			t.Fatalf("failed to describe budgets: %v", err)
		}

		for _, b := range page.Budgets {
			if strings.HasPrefix(aws.ToString(b.BudgetName), prefix) {
				found = append(found, b)
			}
		}
	}

	return found
}

func budgetsGolden(t *testing.T) *golden.Golden {
	t.Helper()

	return golden.New(t, golden.WithIgnoreFields("LastUpdatedTime", "ResultMetadata"))
}

func TestBudgets_BudgetLifecycle(t *testing.T) {
	client := newBudgetsClient(t)
	ctx := t.Context()
	name := "it-budget-lifecycle"

	createTestBudget(t, client, monthlyCostBudget(name), types.NotificationWithSubscribers{
		Notification: actualAbove(80),
		Subscribers:  []types.Subscriber{emailSubscriber("ops@example.com")},
	})

	budgetsGolden(t).Assert(t.Name()+"_describe", describeTestBudget(t, client, name))
	budgetsGolden(t).Assert(t.Name()+"_list", listTestBudgets(t, client, name, 100))

	updated := monthlyCostBudget(name)
	updated.BudgetLimit.Amount = aws.String("250")

	if _, err := client.UpdateBudget(ctx, &budgets.UpdateBudgetInput{
		AccountId: aws.String(budgetsAccountID),
		NewBudget: updated,
	}); err != nil {
		t.Fatalf("failed to update budget: %v", err)
	}

	budgetsGolden(t).Assert(t.Name()+"_updated", describeTestBudget(t, client, name))

	if _, err := client.DeleteBudget(ctx, &budgets.DeleteBudgetInput{
		AccountId:  aws.String(budgetsAccountID),
		BudgetName: aws.String(name),
	}); err != nil {
		t.Fatalf("failed to delete budget: %v", err)
	}

	_, err := client.DescribeBudget(ctx, &budgets.DescribeBudgetInput{
		AccountId:  aws.String(budgetsAccountID),
		BudgetName: aws.String(name),
	})
	budgetsGolden(t).Assert(t.Name()+"_deleted", budgetsErrorOf(t, "describe", err))
}

// TestBudgets_BudgetShapes covers the fields AWS fills in for the different
// kinds of budget.
func TestBudgets_BudgetShapes(t *testing.T) {
	client := newBudgetsClient(t)

	utilization := monthlyCostBudget("it-budget-ri-utilization")
	utilization.BudgetType = types.BudgetTypeRIUtilization
	utilization.BudgetLimit = nil
	utilization.CostFilters = map[string][]string{"Service": {"Amazon Elastic Compute Cloud - Compute"}}

	planned := monthlyCostBudget("it-budget-planned")
	planned.BudgetLimit = nil
	planned.PlannedBudgetLimits = map[string]types.Spend{
		strconv.FormatInt(budgetStartDate().Unix(), 10): {Amount: aws.String("10"), Unit: aws.String("USD")},
		"4102444800": {Amount: aws.String("20"), Unit: aws.String("USD")},
	}

	autoAdjust := monthlyCostBudget("it-budget-auto-adjust")
	autoAdjust.BudgetLimit = nil
	autoAdjust.AutoAdjustData = &types.AutoAdjustData{AutoAdjustType: types.AutoAdjustTypeForecast}

	perUser := monthlyCostBudget("it-budget-per-user")
	perUser.Metrics = []types.Metric{types.MetricPublicOnDemandCost}
	perUser.BudgetLimitDimensions = []types.BudgetLimitDimension{
		{Key: aws.String(string(types.SpendAttributionIamPrincipal)), Type: types.BudgetLimitDimensionTypeDimension},
	}
	perUser.SpendAttributions = []types.SpendAttribution{types.SpendAttributionIamPrincipal}

	for _, budget := range []*types.Budget{utilization, planned, autoAdjust, perUser} {
		createTestBudget(t, client, budget)
	}

	for _, budget := range []*types.Budget{utilization, planned, autoAdjust, perUser} {
		name := aws.ToString(budget.BudgetName)
		budgetsGolden(t).Assert(t.Name()+"_"+name, describeTestBudget(t, client, name))
	}
}

// TestBudgets_CustomPeriodDefaults checks the dates a CUSTOM budget without a
// TimePeriod gets.
func TestBudgets_CustomPeriodDefaults(t *testing.T) {
	client := newBudgetsClient(t)
	name := "it-budget-custom-defaults"

	budget := monthlyCostBudget(name)
	budget.TimeUnit = types.TimeUnitCustom
	budget.TimePeriod = nil

	before := time.Now().UTC().Truncate(24 * time.Hour)
	createTestBudget(t, client, budget)
	after := time.Now().UTC().Truncate(24 * time.Hour)

	period := describeTestBudget(t, client, name).TimePeriod

	if start := aws.ToTime(period.Start); !start.Equal(before) && !start.Equal(after) {
		t.Errorf("default start = %s, want the current day", start)
	}

	if end := aws.ToTime(period.End); !end.Equal(time.Date(2087, time.June, 15, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("default end = %s, want 2087-06-15", end)
	}
}

// TestBudgets_FilterExpression checks that the filter expression of a budget
// is returned unless ShowFilterExpression is false.
func TestBudgets_FilterExpression(t *testing.T) {
	client := newBudgetsClient(t)
	name := "it-budget-filter-expression"

	budget := monthlyCostBudget(name)
	budget.Metrics = []types.Metric{types.MetricUnblendedCost}
	budget.FilterExpression = &types.Expression{
		Dimensions: &types.ExpressionDimensionValues{Key: types.DimensionService, Values: []string{"Amazon Simple Storage Service"}},
	}
	createTestBudget(t, client, budget)

	budgetsGolden(t).Assert(t.Name()+"_default", describeTestBudget(t, client, name))
	budgetsGolden(t).Assert(t.Name()+"_list", listTestBudgets(t, client, name, 100))

	hidden, err := client.DescribeBudget(t.Context(), &budgets.DescribeBudgetInput{
		AccountId:            aws.String(budgetsAccountID),
		BudgetName:           aws.String(name),
		ShowFilterExpression: aws.Bool(false),
	})
	if err != nil {
		t.Fatalf("failed to describe budget: %v", err)
	}

	budgetsGolden(t).Assert(t.Name()+"_hidden", hidden)

	listed, err := client.DescribeBudgets(t.Context(), &budgets.DescribeBudgetsInput{
		AccountId:            aws.String(budgetsAccountID),
		ShowFilterExpression: aws.Bool(false),
	})
	if err != nil {
		t.Fatalf("failed to describe budgets: %v", err)
	}

	for _, b := range listed.Budgets {
		if aws.ToString(b.BudgetName) == name && b.FilterExpression != nil {
			t.Errorf("DescribeBudgets returned the filter expression although ShowFilterExpression is false")
		}
	}
}

func TestBudgets_BudgetErrors(t *testing.T) {
	client := newBudgetsClient(t)
	ctx := t.Context()
	existing := "it-budget-errors"
	createTestBudget(t, client, monthlyCostBudget(existing))

	create := func(accountID string, mutate func(*types.Budget)) error {
		budget := monthlyCostBudget("it-budget-errors-new")
		mutate(budget)

		_, err := client.CreateBudget(ctx, &budgets.CreateBudgetInput{AccountId: aws.String(accountID), Budget: budget})

		return err
	}

	_, updateErr := client.UpdateBudget(ctx, &budgets.UpdateBudgetInput{
		AccountId: aws.String(budgetsAccountID),
		NewBudget: monthlyCostBudget("it-budget-missing"),
	})
	_, deleteErr := client.DeleteBudget(ctx, &budgets.DeleteBudgetInput{
		AccountId:  aws.String(budgetsAccountID),
		BudgetName: aws.String("it-budget-missing"),
	})
	_, tokenErr := client.DescribeBudgets(ctx, &budgets.DescribeBudgetsInput{
		AccountId: aws.String(budgetsAccountID),
		NextToken: aws.String("not-a-token"),
	})
	_, pageSizeErr := client.DescribeBudgets(ctx, &budgets.DescribeBudgetsInput{
		AccountId:  aws.String(budgetsAccountID),
		MaxResults: aws.Int32(1001),
	})

	outcomes := []budgetsErrorOutcome{
		budgetsErrorOf(t, "duplicate name", create(budgetsAccountID, func(b *types.Budget) { b.BudgetName = aws.String(existing) })),
		budgetsErrorOf(t, "colon in name", create(budgetsAccountID, func(b *types.Budget) { b.BudgetName = aws.String("a:b") })),
		budgetsErrorOf(t, "other account", create("111111111111", func(*types.Budget) {})),
		budgetsErrorOf(t, "no limit", create(budgetsAccountID, func(b *types.Budget) { b.BudgetLimit = nil })),
		budgetsErrorOf(t, "both kinds of limit", create(budgetsAccountID, func(b *types.Budget) {
			b.PlannedBudgetLimits = map[string]types.Spend{"1704067200": {Amount: aws.String("1"), Unit: aws.String("USD")}}
		})),
		budgetsErrorOf(t, "filter expression and cost filters", create(budgetsAccountID, func(b *types.Budget) {
			b.CostFilters = map[string][]string{"Region": {"us-east-1"}}
			b.FilterExpression = &types.Expression{
				Dimensions: &types.ExpressionDimensionValues{Key: types.DimensionRegion, Values: []string{"us-east-1"}},
			}
		})),
		budgetsErrorOf(t, "two metrics", create(budgetsAccountID, func(b *types.Budget) {
			b.Metrics = []types.Metric{types.MetricBlendedCost, types.MetricUnblendedCost}
		})),
		budgetsErrorOf(t, "custom period that already ended", create(budgetsAccountID, func(b *types.Budget) {
			b.TimeUnit = types.TimeUnitCustom
			b.TimePeriod = &types.TimePeriod{End: budgetStartDate()}
		})),
		budgetsErrorOf(t, "update missing", updateErr),
		budgetsErrorOf(t, "delete missing", deleteErr),
		budgetsErrorOf(t, "invalid token", tokenErr),
		budgetsErrorOf(t, "page size", pageSizeErr),
	}

	golden.New(t).Assert(t.Name(), outcomes)
}

func TestBudgets_Pagination(t *testing.T) {
	client := newBudgetsClient(t)
	names := []string{"it-budget-page-a", "it-budget-page-b", "it-budget-page-c"}

	for _, name := range names {
		createTestBudget(t, client, monthlyCostBudget(name))
	}

	var got []string
	for _, b := range listTestBudgets(t, client, "it-budget-page-", 1) {
		got = append(got, aws.ToString(b.BudgetName))
	}

	if !slices.Equal(got, names) {
		t.Errorf("paged budget names = %v, want %v", got, names)
	}
}

func performanceHistory(t *testing.T, client *budgets.Client, name string) *types.BudgetPerformanceHistory {
	t.Helper()

	out, err := client.DescribeBudgetPerformanceHistory(t.Context(), &budgets.DescribeBudgetPerformanceHistoryInput{
		AccountId:  aws.String(budgetsAccountID),
		BudgetName: aws.String(name),
	})
	if err != nil {
		t.Fatalf("failed to describe performance history of %s: %v", name, err)
	}

	return out.BudgetPerformanceHistory
}

// TestBudgets_PerformanceHistory checks the number of periods kept per time
// unit: 60 days, the current month and 12 before it, the current quarter and
// 3 before it, and none for the other units.
func TestBudgets_PerformanceHistory(t *testing.T) {
	client := newBudgetsClient(t)

	for _, tt := range []struct {
		unit types.TimeUnit
		want int
	}{
		{types.TimeUnitDaily, 60},
		{types.TimeUnitMonthly, 13},
		{types.TimeUnitQuarterly, 4},
		{types.TimeUnitAnnually, 0},
	} {
		name := "it-budget-history-" + strings.ToLower(string(tt.unit))
		budget := monthlyCostBudget(name)
		budget.TimeUnit = tt.unit
		createTestBudget(t, client, budget)

		if got := len(performanceHistory(t, client, name).BudgetedAndActualAmountsList); got != tt.want {
			t.Errorf("%s history has %d periods, want %d", tt.unit, got, tt.want)
		}
	}

	golden.New(t, golden.WithIgnoreFields("Start", "End")).
		Assert(t.Name()+"_quarterly", performanceHistory(t, client, "it-budget-history-quarterly"))

	_, err := client.DescribeBudgetPerformanceHistory(t.Context(), &budgets.DescribeBudgetPerformanceHistoryInput{
		AccountId:  aws.String(budgetsAccountID),
		BudgetName: aws.String("it-budget-missing"),
	})
	golden.New(t).Assert(t.Name()+"_missing", budgetsErrorOf(t, "missing", err))
}

func TestBudgets_Spend(t *testing.T) {
	client := newBudgetsClient(t)
	ctx := t.Context()

	total := monthlyCostBudget("it-budget-spend-total")
	total.Metrics = []types.Metric{types.MetricEstimatedContractedCost}
	createTestBudget(t, client, total)

	perUser := monthlyCostBudget("it-budget-spend-per-user")
	perUser.Metrics = []types.Metric{types.MetricPublicOnDemandCost}
	perUser.SpendAttributions = []types.SpendAttribution{types.SpendAttributionIamPrincipal}
	createTestBudget(t, client, perUser)

	plain := monthlyCostBudget("it-budget-spend-plain")
	createTestBudget(t, client, plain)

	spend := func(name *string, groupBy ...types.GroupDefinition) (*budgets.DescribeBudgetSpendOutput, error) {
		return client.DescribeBudgetSpend(ctx, &budgets.DescribeBudgetSpendInput{
			AccountId:  aws.String(budgetsAccountID),
			BudgetName: name,
			GroupBy:    groupBy,
		})
	}
	byPrincipal := types.GroupDefinition{
		Key:  aws.String(string(types.SpendAttributionIamPrincipal)),
		Type: types.BudgetLimitDimensionTypeDimension,
	}

	for _, tt := range []struct {
		name    string
		budget  *string
		groupBy []types.GroupDefinition
	}{
		{"total", total.BudgetName, nil},
		{"grouped", perUser.BudgetName, []types.GroupDefinition{byPrincipal}},
	} {
		out, err := spend(tt.budget, tt.groupBy...)
		if err != nil {
			t.Fatalf("failed to describe spend (%s): %v", tt.name, err)
		}

		golden.New(t, golden.WithIgnoreFields("Start", "End", "ResultMetadata")).Assert(t.Name()+"_"+tt.name, out)
	}

	principalSpend := func(id string) (*budgets.DescribeBudgetSpendForPrincipalOutput, error) {
		return client.DescribeBudgetSpendForPrincipal(ctx, &budgets.DescribeBudgetSpendForPrincipalInput{
			AccountId: aws.String(budgetsAccountID),
			Principal: &types.SpendPrincipal{Id: aws.String(id), Type: types.SpendPrincipalTypeIamPrincipal},
		})
	}

	out, err := principalSpend("arn:aws:iam::000000000000:user/alice")
	if err != nil {
		t.Fatalf("failed to describe spend of a principal: %v", err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_principal", out)

	_, plainErr := spend(plain.BudgetName)
	_, groupErr := spend(total.BudgetName, byPrincipal)
	_, principalErr := principalSpend("alice")

	golden.New(t).Assert(t.Name()+"_errors", []budgetsErrorOutcome{
		budgetsErrorOf(t, "metric without spend", plainErr),
		budgetsErrorOf(t, "group without attribution", groupErr),
		budgetsErrorOf(t, "principal id", principalErr),
	})
}
