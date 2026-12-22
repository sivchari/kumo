package budgets

import (
	"reflect"
	"regexp"
	"slices"
	"time"
)

// History retention AWS documents for budget performance history.
const (
	dailyHistoryDays        = 60
	monthlyHistoryMonths    = 12
	quarterlyHistoryPeriods = 3
)

// historyWindowStart returns the oldest period start AWS keeps history for,
// and false for time units without history. AWS documents history for DAILY,
// MONTHLY and QUARTERLY budgets only.
func historyWindowStart(unit string, t time.Time) (time.Time, bool) {
	current := periodStart(unit, t)

	switch unit {
	case timeUnitDaily:
		// The 60 days include the current one, unlike the months and
		// quarters, which are counted before the current period.
		return current.AddDate(0, 0, 1-dailyHistoryDays), true
	case timeUnitMonthly:
		return current.AddDate(0, -monthlyHistoryMonths, 0), true
	case timeUnitQuarterly:
		return current.AddDate(0, -quarterlyHistoryPeriods*monthsPerQuarter, 0), true
	default:
		return time.Time{}, false
	}
}

// budgetPerformance lists the budget periods from the start of the budget (or
// the retention window) up to t, comparing the limit to the actual spend,
// which is zero because kumo has no cost data.
func budgetPerformance(b *Budget, filter *TimePeriod, t time.Time) []BudgetedAndActualAmounts {
	out := []BudgetedAndActualAmounts{}

	window, ok := historyWindowStart(b.TimeUnit, t)
	if !ok {
		return out
	}

	from := window
	if b.TimePeriod != nil && b.TimePeriod.Start != nil {
		from = latest(from, periodStart(b.TimeUnit, fromEpochSeconds(*b.TimePeriod.Start)))
	}

	unit := spendUnit(b, t)

	for start := from; !start.After(t); start = nextPeriodStart(b.TimeUnit, start) {
		end := nextPeriodStart(b.TimeUnit, start)
		if !periodInFilter(start, end, filter) || !periodInBudget(b, start) {
			continue
		}

		startSeconds, endSeconds := epochSeconds(start), epochSeconds(end)
		entry := BudgetedAndActualAmounts{
			ActualAmount: zeroSpend(unit),
			TimePeriod:   &TimePeriod{Start: &startSeconds, End: &endSeconds},
		}

		if limit := periodLimit(b, start); limit != nil {
			entry.BudgetedAmount = limit
		}

		out = append(out, entry)
	}

	return out
}

func latest(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}

	return b
}

// periodInFilter reports whether the period [start, end) overlaps the filter.
func periodInFilter(start, end time.Time, filter *TimePeriod) bool {
	if filter == nil {
		return true
	}

	if filter.Start != nil && epochSeconds(end) <= *filter.Start {
		return false
	}

	return filter.End == nil || epochSeconds(start) < *filter.End
}

// periodInBudget reports whether the period starts before the budget ends.
func periodInBudget(b *Budget, start time.Time) bool {
	return b.TimePeriod == nil || b.TimePeriod.End == nil || epochSeconds(start) < *b.TimePeriod.End
}

// periodLimit returns the limit of the period starting at start.
func periodLimit(b *Budget, start time.Time) *Spend {
	if len(b.PlannedBudgetLimits) > 0 {
		if spend, ok := plannedLimitFor(b.TimeUnit, b.PlannedBudgetLimits, start); ok {
			return &spend
		}
	}

	if b.BudgetLimit == nil {
		return nil
	}

	return clone(b.BudgetLimit)
}

// describeBudgetPerformanceHistory implements the DescribeBudgetPerformanceHistory API.
func (s *Service) describeBudgetPerformanceHistory(req *DescribeBudgetPerformanceHistoryRequest) (*DescribeBudgetPerformanceHistoryResponse, error) {
	if err := validateBudgetName(req.BudgetName); err != nil {
		return nil, err
	}

	pageSize, err := validateMaxResults(req.MaxResults, defaultPageSize, maxPageSize)
	if err != nil {
		return nil, err
	}

	if err := validateRequestPeriod(req.TimePeriod); err != nil {
		return nil, err
	}

	b, gerr := s.storage.GetBudget(req.BudgetName)
	if gerr != nil {
		return nil, gerr
	}

	page, next, err := paginate(budgetPerformance(b, req.TimePeriod, now()), pageSize, req.NextToken)
	if err != nil {
		return nil, err
	}

	return &DescribeBudgetPerformanceHistoryResponse{
		BudgetPerformanceHistory: &BudgetPerformanceHistory{
			BillingViewArn:               b.BillingViewArn,
			BudgetName:                   b.BudgetName,
			BudgetType:                   b.BudgetType,
			BudgetedAndActualAmountsList: page,
			CostFilters:                  b.CostFilters,
			CostTypes:                    b.CostTypes,
			FilterExpression:             b.FilterExpression,
			Metrics:                      b.Metrics,
			TimeUnit:                     b.TimeUnit,
		},
		NextToken: next,
	}, nil
}

// validateSpendGroupBy checks the grouping of DescribeBudgetSpend against the
// budget's SpendAttributions.
func validateSpendGroupBy(b *Budget, groupBy []GroupDefinition, filter *Expression) *Error {
	if len(groupBy) > 1 {
		return invalidParameter("At most one GroupBy entry can be specified")
	}

	if len(groupBy) == 0 && filter == nil {
		return nil
	}

	if len(b.SpendAttributions) == 0 {
		return invalidParameter("Budget %s has no SpendAttributions to group or filter by", b.BudgetName)
	}

	attribution := b.SpendAttributions[0]

	for _, g := range groupBy {
		if g.Type != limitDimensionType || g.Key != attribution {
			return invalidParameter("GroupBy must be a %s entry whose key is the budget's SpendAttributions value %s", limitDimensionType, attribution)
		}
	}

	return validateSpendFilter(filter, attribution)
}

// validateSpendFilter checks that filter selects 1 to 20 principals by the
// budget's SpendAttributions value.
func validateSpendFilter(filter *Expression, attribution string) *Error {
	if filter == nil {
		return nil
	}

	d := filter.Dimensions
	if d == nil || d.Key != attribution || !reflect.DeepEqual(filter, &Expression{Dimensions: d}) {
		return invalidParameter("FilterExpression must be one Dimensions clause whose key is %s", attribution)
	}

	if len(d.MatchOptions) > 0 && !slices.Equal(d.MatchOptions, []string{matchEquals}) {
		return invalidParameter("FilterExpression supports the %s match option only", matchEquals)
	}

	if len(d.Values) < 1 || len(d.Values) > maxSingleSpendIDs {
		return invalidParameter("FilterExpression must specify between 1 and %d principal IDs", maxSingleSpendIDs)
	}

	return nil
}

var (
	identityUserIDPattern = regexp.MustCompile(`^([0-9a-f]{10}-)?[A-Fa-f0-9]{8}-[A-Fa-f0-9]{4}-[A-Fa-f0-9]{4}-[A-Fa-f0-9]{4}-[A-Fa-f0-9]{12}$`)
	iamPrincipalPattern   = regexp.MustCompile(`^arn:aws(-[a-z]+)*:(iam::[0-9]{12}:(root|(role|user)/([\x21-\x7E]{1,510}/)?[A-Za-z0-9+=,.@_-]{1,64})|` +
		`sts::[0-9]{12}:(assumed-role/[A-Za-z0-9+=,.@_-]{1,64}/[A-Za-z0-9+=,.@_-]{2,64}|federated-user/[A-Za-z0-9+=,.@_-]{2,32}))$`)
)

// validatePrincipal checks that the ID of a principal has the form of its type.
func validatePrincipal(p *SpendPrincipal) *Error {
	if p == nil || p.ID == "" {
		return invalidParameter("Principal Id is required")
	}

	if err := checkEnum("Principal Type", p.Type, spendAttributions); err != nil {
		return err
	}

	pattern := identityUserIDPattern
	if p.Type == spendAttributionIAMPrincipal {
		pattern = iamPrincipalPattern
	}

	if !pattern.MatchString(p.ID) {
		return invalidParameter("Principal Id %q is not a valid %s ID", p.ID, p.Type)
	}

	return nil
}

// describeBudgetSpend implements the DescribeBudgetSpend API.
//
// kumo has no spend data, so no principal has spend: a budget without a
// per-principal grouping reports one row with zero spend and a budget grouped
// by principal reports no rows.
func (s *Service) describeBudgetSpend(req *DescribeBudgetSpendRequest) (*DescribeBudgetSpendResponse, error) {
	if err := validateBudgetName(req.BudgetName); err != nil {
		return nil, err
	}

	pageSize, err := validateMaxResults(req.MaxResults, defaultSpendPageSize, maxSpendPageSize)
	if err != nil {
		return nil, err
	}

	b, gerr := s.storage.GetBudget(req.BudgetName)
	if gerr != nil {
		return nil, gerr
	}

	if !usesContractedMetric(b) {
		return nil, invalidParameter("Budget %s does not use PublicOnDemandCost or EstimatedContractedCost", b.BudgetName)
	}

	if err := validateSpendGroupBy(b, req.GroupBy, req.FilterExpression); err != nil {
		return nil, err
	}

	t := now()
	groups := req.GroupBy

	if len(groups) == 0 {
		for _, d := range b.BudgetLimitDimensions {
			groups = append(groups, GroupDefinition(d))
		}
	}

	rows := []SpendGroup{}
	if len(groups) == 0 {
		rows = append(rows, SpendGroup{Keys: []string{}, LimitStatus: limitStatusWithin, Spend: zeroSpend(spendUnit(b, t))})
	}

	page, next, err := paginate(rows, pageSize, req.NextToken)
	if err != nil {
		return nil, err
	}

	period := currentPeriod(b, t)

	return &DescribeBudgetSpendResponse{
		BudgetLimit:           currentLimit(b, t),
		BudgetLimitDimensions: b.BudgetLimitDimensions,
		GroupDefinitions:      groups,
		NextToken:             next,
		SpendByGroup:          page,
		TimePeriod:            &period,
	}, nil
}

// describeBudgetSpendForPrincipal implements the DescribeBudgetSpendForPrincipal API.
//
// kumo has no spend data, so no principal has spend in any budget.
func (s *Service) describeBudgetSpendForPrincipal(req *DescribeBudgetSpendForPrincipalRequest) (*DescribeBudgetSpendForPrincipalResponse, error) {
	if err := validatePrincipal(req.Principal); err != nil {
		return nil, err
	}

	pageSize, err := validateMaxResults(req.MaxResults, defaultSpendPageSize, maxSpendPageSize)
	if err != nil {
		return nil, err
	}

	page, next, err := paginate([]PerBudgetSpendItem{}, pageSize, req.NextToken)
	if err != nil {
		return nil, err
	}

	return &DescribeBudgetSpendForPrincipalResponse{SpendByBudget: page, NextToken: next}, nil
}
