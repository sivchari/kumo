package budgets

import (
	"slices"
	"testing"
	"time"
)

func date(year int, month time.Month, day int) time.Time {
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}

func TestPlannedLimitFor_Periods(t *testing.T) {
	t.Parallel()

	const march, april = "3", "4"

	// The keys are an hour past the month start, as in the examples of the
	// API reference.
	planned := map[string]Spend{
		"1709254800": {Amount: march, Unit: "USD"},
		"1711933200": {Amount: april, Unit: "USD"},
	}

	tests := []struct {
		name  string
		start time.Time
		want  string
	}{
		{"before the plan", date(2024, time.January, 1), march},
		{"first month", date(2024, time.March, 1), march},
		{"second month", date(2024, time.April, 1), april},
		{"after the plan", date(2024, time.July, 1), april},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, ok := plannedLimitFor(timeUnitMonthly, planned, tt.start)
			if !ok || got.Amount != tt.want {
				t.Errorf("plannedLimitFor = %q, %v, want %q", got.Amount, ok, tt.want)
			}
		})
	}
}

func TestBudgetPerformance_Window(t *testing.T) {
	t.Parallel()

	now := date(2024, time.June, 20)
	start := epochSeconds(date(2020, time.January, 1))
	recent := epochSeconds(date(2024, time.April, 15))

	tests := []struct {
		name   string
		unit   string
		start  float64
		filter *TimePeriod
		want   int
	}{
		{"daily", timeUnitDaily, start, nil, 60},
		{"monthly", timeUnitMonthly, start, nil, 13},
		{"quarterly", timeUnitQuarterly, start, nil, 4},
		{"started recently", timeUnitMonthly, recent, nil, 3},
		{"filtered", timeUnitMonthly, start, &TimePeriod{Start: &recent}, 3},
		{"weekly has no history", timeUnitWeekly, start, nil, 0},
		{"annually has no history", timeUnitAnnually, start, nil, 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			b := &Budget{TimeUnit: tt.unit, TimePeriod: &TimePeriod{Start: &tt.start}}

			got := budgetPerformance(b, tt.filter, now)
			if got == nil || len(got) != tt.want {
				t.Errorf("periods = %d (nil: %v), want %d", len(got), got == nil, tt.want)
			}
		})
	}
}

func TestFindTransition_Statuses(t *testing.T) {
	t.Parallel()

	tests := []struct {
		status    string
		execution string
		succeeded string
		errCode   string
	}{
		{statusStandby, executionApprove, statusExecutionSuccess, ""},
		{statusPending, executionApprove, statusExecutionSuccess, ""},
		{statusExecutionFailure, executionRetry, statusExecutionSuccess, ""},
		{statusReverseFailure, executionRetry, statusReverseSuccess, ""},
		{statusExecutionSuccess, executionReverse, statusReverseSuccess, ""},
		{statusReverseSuccess, executionReset, statusStandby, ""},
		{statusExecutionSuccess, executionReset, "", errInvalidParameter},
		{statusStandby, executionReverse, "", errInvalidParameter},
		{statusExecutionInProgress, executionApprove, "", errResourceLocked},
	}

	for _, tt := range tests {
		t.Run(tt.status+"_"+tt.execution, func(t *testing.T) {
			t.Parallel()

			tr, err := findTransition(tt.status, tt.execution)

			code := ""
			if err != nil {
				code = err.Code
			}

			if code != tt.errCode || tr.succeeded != tt.succeeded {
				t.Errorf("findTransition = %q, %q, want %q, %q", tr.succeeded, code, tt.succeeded, tt.errCode)
			}
		})
	}
}

func TestUnmarshalJSON_FailsInterruptedExecutions(t *testing.T) {
	t.Parallel()

	source := NewMemoryStorage()
	source.Budgets["b"] = &BudgetRecord{
		Budget:  &Budget{BudgetName: "b"},
		Actions: []*ActionRecord{{Action: &Action{ActionID: "a", BudgetName: "b", Status: statusExecutionInProgress}}},
	}

	data, err := source.MarshalJSON()
	if err != nil {
		t.Fatalf("MarshalJSON: %v", err)
	}

	restored := NewMemoryStorage()
	if err := restored.UnmarshalJSON(data); err != nil {
		t.Fatalf("UnmarshalJSON: %v", err)
	}

	action, gerr := restored.GetAction("b", "a")
	if gerr != nil {
		t.Fatalf("GetAction: %v", gerr)
	}

	if action.Status != statusExecutionFailure {
		t.Errorf("status = %s, want %s", action.Status, statusExecutionFailure)
	}
}

// What an execution changed must survive a restart, so that it can still be
// reversed.
func TestFinishExecution_PersistsChanges(t *testing.T) {
	t.Parallel()

	source := NewMemoryStorage()
	source.Budgets["b"] = &BudgetRecord{
		Budget:  &Budget{BudgetName: "b"},
		Actions: []*ActionRecord{{Action: &Action{ActionID: "a", BudgetName: "b", Status: statusStandby}}},
	}

	execution, gerr := source.BeginExecution("b", "a", executionApprove)
	if gerr != nil {
		t.Fatalf("BeginExecution: %v", gerr)
	}

	change := Change{Kind: ChangeEC2Instance, Target: "i-1"}
	source.FinishExecution(execution, []Change{change}, nil)

	data, err := source.MarshalJSON()
	if err != nil {
		t.Fatalf("MarshalJSON: %v", err)
	}

	restored := NewMemoryStorage()
	if err := restored.UnmarshalJSON(data); err != nil {
		t.Fatalf("UnmarshalJSON: %v", err)
	}

	reverse, gerr := restored.BeginExecution("b", "a", executionReverse)
	if gerr != nil {
		t.Fatalf("BeginExecution: %v", gerr)
	}

	if !slices.Equal(reverse.applied, []Change{change}) {
		t.Errorf("changes to reverse = %v, want %v", reverse.applied, change)
	}
}

func TestValidateExpression_Filters(t *testing.T) {
	t.Parallel()

	product := func(values []string, options ...string) *Expression {
		return &Expression{ProductAttributes: &ProductAttributeValues{Key: "model", Values: values, MatchOptions: options}}
	}

	tests := []struct {
		name       string
		expression *Expression
		valid      bool
	}{
		{"dimension", &Expression{Dimensions: &ExpressionDimensionValues{Key: "SERVICE", Values: []string{"s3"}}}, true},
		{"unknown dimension", &Expression{Dimensions: &ExpressionDimensionValues{Key: "NOPE", Values: []string{"s3"}}}, false},
		{"nested invalid", &Expression{Not: &Expression{Or: []Expression{{Tags: &TagValues{Values: []string{}}}}}}, false},
		{"product equals", product([]string{"m"}, matchEquals), true},
		{"product absent", product(nil, matchAbsent), true},
		{"product absent with values", product([]string{"m"}, matchAbsent), false},
		{"product case sensitive alone", product([]string{"m"}, matchCaseSensitive), false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if err := validateExpression(tt.expression); (err == nil) != tt.valid {
				t.Errorf("validateExpression = %v, want valid %v", err, tt.valid)
			}
		})
	}
}

func TestPaginate_Tokens(t *testing.T) {
	t.Parallel()

	items := []int{1, 2, 3, 4, 5}

	var got []int

	token := ""

	for {
		page, next, err := paginate(items, 2, token)
		if err != nil {
			t.Fatalf("paginate: %v", err)
		}

		got = append(got, page...)

		if next == "" {
			break
		}

		token = next
	}

	if !slices.Equal(got, items) {
		t.Errorf("paged items = %v, want %v", got, items)
	}

	for _, invalid := range []string{"%", "bm90LWEtdG9rZW4", encodeToken(6), encodeToken(-1)} {
		if _, _, err := paginate(items, 2, invalid); err == nil || err.Code != errInvalidNextToken {
			t.Errorf("paginate(%q) error = %v, want %s", invalid, err, errInvalidNextToken)
		}
	}
}
