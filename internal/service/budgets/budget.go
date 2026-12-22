package budgets

import (
	"slices"
	"strconv"
	"time"
)

// prepareBudget normalizes a caller-supplied budget for storage: it drops the
// fields only the service may set and fills the defaults AWS applies.
func prepareBudget(in *Budget, t time.Time) *Budget {
	b := clone(in)

	b.CalculatedSpend = nil
	b.HealthStatus = nil
	b.SpendSummary = nil

	if b.AutoAdjustData != nil {
		b.AutoAdjustData.LastAutoAdjustTime = nil

		if b.AutoAdjustData.HistoricalOptions != nil {
			b.AutoAdjustData.HistoricalOptions.LookBackAvailablePeriods = nil
		}
	}

	if isUtilizationType(b.BudgetType) && b.BudgetLimit == nil {
		b.BudgetLimit = &Spend{Amount: strconv.Itoa(int(utilizationLimit)), Unit: utilizationUnit}
	}

	if b.BudgetType == budgetTypeCost && len(b.Metrics) == 0 && b.FilterExpression == nil {
		b.CostTypes = withCostTypeDefaults(b.CostTypes)
	}

	if b.TimeUnit != timeUnitCustom {
		applyDefaultTimePeriod(b, t)
	}

	updated := epochSeconds(t)
	b.LastUpdatedTime = &updated

	return b
}

// withCostTypeDefaults fills every unset CostTypes flag with the documented
// default.
func withCostTypeDefaults(c *CostTypes) *CostTypes {
	if c == nil {
		c = &CostTypes{}
	}

	for _, flag := range []**bool{
		&c.IncludeCredit, &c.IncludeDiscount, &c.IncludeOtherSubscription, &c.IncludeRecurring,
		&c.IncludeRefund, &c.IncludeSubscription, &c.IncludeSupport, &c.IncludeTax, &c.IncludeUpfront,
	} {
		if *flag == nil {
			enabled := true
			*flag = &enabled
		}
	}

	for _, flag := range []**bool{&c.UseAmortized, &c.UseBlended} {
		if *flag == nil {
			disabled := false
			*flag = &disabled
		}
	}

	return c
}

// plannedLimitFor returns the planned limit that applies to the period of
// unit starting at start: the latest entry in or before that period, or the
// first entry when the plan has not started yet.
func plannedLimitFor(unit string, planned map[string]Spend, start time.Time) (Spend, bool) {
	var (
		best      Spend
		bestStart time.Time
		earliest  Spend
		first     time.Time
		found     bool
		haveFirst bool
	)

	for key, spend := range planned {
		keyTime, ok := parseEpochKey(key)
		if !ok {
			continue
		}

		if !haveFirst || keyTime.Before(first) {
			earliest, first, haveFirst = spend, keyTime, true
		}

		// Keys need not fall on a period boundary: the examples of the API
		// reference are an hour or a day past it.
		if !periodStart(unit, keyTime).After(start) && (!found || keyTime.After(bestStart)) {
			best, bestStart, found = spend, keyTime, true
		}
	}

	if found {
		return best, true
	}

	return earliest, haveFirst
}

// currentLimit returns the limit of the budget period containing t, if the
// budget has one.
func currentLimit(b *Budget, t time.Time) *Spend {
	if len(b.PlannedBudgetLimits) > 0 {
		if spend, ok := plannedLimitFor(b.TimeUnit, b.PlannedBudgetLimits, periodStart(b.TimeUnit, t)); ok {
			return &spend
		}
	}

	if b.BudgetLimit == nil {
		return nil
	}

	return clone(b.BudgetLimit)
}

// spendUnit returns the unit the budget measures spend in.
func spendUnit(b *Budget, t time.Time) string {
	if limit := currentLimit(b, t); limit != nil {
		return limit.Unit
	}

	return defaultCostUnit
}

// zeroSpend is the spend of an account without cost data.
func zeroSpend(unit string) *Spend {
	return &Spend{Amount: zeroAmount, Unit: unit}
}

// showFilterExpression reports whether a describe request asked to see filter
// expressions. They are shown unless the flag is explicitly false: the sample
// requests of the API reference omit it and their responses carry the filter,
// and clients that never set it would otherwise lose the filter when they
// write a budget back.
func showFilterExpression(flag *bool) bool {
	return flag == nil || *flag
}

// presentBudget renders a stored budget the way DescribeBudget reports it.
//
// kumo has no cost data, so the actual spend is zero and there is no forecast,
// which AWS only produces once an account has weeks of usage history.
func presentBudget(stored *Budget, showFilter bool, t time.Time) *Budget {
	b := clone(stored)
	unit := spendUnit(b, t)

	b.CalculatedSpend = &CalculatedSpend{ActualSpend: zeroSpend(unit)}

	if limit := currentLimit(b, t); limit != nil {
		b.BudgetLimit = limit
	}

	if usesContractedMetric(b) {
		b.SpendSummary = spendSummary(b, unit)
	}

	// The Terraform AWS provider dereferences HistoricalOptions whenever
	// AutoAdjustData is present.
	if b.AutoAdjustData != nil && b.AutoAdjustData.HistoricalOptions == nil {
		b.AutoAdjustData.HistoricalOptions = &HistoricalOptions{}
	}

	if !showFilter {
		b.FilterExpression = nil
	}

	return b
}

// spendSummary returns the summary of a period without spend. The counts of
// limits and principals exist only for budgets with per-principal limits.
func spendSummary(b *Budget, unit string) *SpendSummary {
	summary := &SpendSummary{TotalSpend: zeroSpend(unit)}

	if len(b.BudgetLimitDimensions) > 0 {
		var limitsReached, principals int32

		summary.LimitsReached = &limitsReached
		summary.PrincipalsWithSpend = &principals
	}

	return summary
}

// usesContractedMetric reports whether the budget tracks PublicOnDemandCost or
// EstimatedContractedCost, the metrics that carry a SpendSummary.
func usesContractedMetric(b *Budget) bool {
	return slices.Contains(b.Metrics, "PublicOnDemandCost") || slices.Contains(b.Metrics, "EstimatedContractedCost")
}

// createBudget implements the CreateBudget API.
func (s *Service) createBudget(req *CreateBudgetRequest) (*EmptyResponse, error) {
	if err := validateBudget(req.Budget); err != nil {
		return nil, err
	}

	if err := validateNotificationsWithSubscribers(req.NotificationsWithSubscribers); err != nil {
		return nil, err
	}

	if err := validateTags(req.ResourceTags); err != nil {
		return nil, err
	}

	if err := s.storage.CreateBudget(prepareBudget(req.Budget, now()), req.NotificationsWithSubscribers, req.ResourceTags); err != nil {
		return nil, err
	}

	return &EmptyResponse{}, nil
}

// describeBudget implements the DescribeBudget API.
func (s *Service) describeBudget(req *DescribeBudgetRequest) (*DescribeBudgetResponse, error) {
	if err := validateBudgetName(req.BudgetName); err != nil {
		return nil, err
	}

	b, err := s.storage.GetBudget(req.BudgetName)
	if err != nil {
		return nil, err
	}

	return &DescribeBudgetResponse{Budget: presentBudget(b, showFilterExpression(req.ShowFilterExpression), now())}, nil
}

// describeBudgets implements the DescribeBudgets API.
func (s *Service) describeBudgets(req *DescribeBudgetsRequest) (*DescribeBudgetsResponse, error) {
	pageSize, err := validateMaxResults(req.MaxResults, defaultBudgetsPageSize, maxBudgetsPageSize)
	if err != nil {
		return nil, err
	}

	if err := validateFilterMetrics(req.Metrics); err != nil {
		return nil, err
	}

	page, next, err := paginate(s.storage.ListBudgets(req.Metrics), pageSize, req.NextToken)
	if err != nil {
		return nil, err
	}

	showFilter := showFilterExpression(req.ShowFilterExpression)
	current := now()
	out := make([]Budget, 0, len(page))

	for i := range page {
		out = append(out, *presentBudget(&page[i], showFilter, current))
	}

	return &DescribeBudgetsResponse{Budgets: out, NextToken: next}, nil
}

// updateBudget implements the UpdateBudget API.
func (s *Service) updateBudget(req *UpdateBudgetRequest) (*EmptyResponse, error) {
	if err := validateBudget(req.NewBudget); err != nil {
		return nil, err
	}

	if err := s.storage.UpdateBudget(prepareBudget(req.NewBudget, now())); err != nil {
		return nil, err
	}

	return &EmptyResponse{}, nil
}

// deleteBudget implements the DeleteBudget API.
func (s *Service) deleteBudget(req *DeleteBudgetRequest) (*EmptyResponse, error) {
	if err := validateBudgetName(req.BudgetName); err != nil {
		return nil, err
	}

	if err := s.storage.DeleteBudget(req.BudgetName); err != nil {
		return nil, err
	}

	return &EmptyResponse{}, nil
}
