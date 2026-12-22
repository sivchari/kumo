package budgets

import "context"

// validateActionKey checks the budget name and action ID that identify an action.
func validateActionKey(budgetName, actionID string) *Error {
	if err := validateBudgetName(budgetName); err != nil {
		return err
	}

	return validateActionID(actionID)
}

// createBudgetAction implements the CreateBudgetAction API.
func (s *Service) createBudgetAction(req *CreateBudgetActionRequest) (*CreateBudgetActionResponse, error) {
	if err := validateBudgetName(req.BudgetName); err != nil {
		return nil, err
	}

	action := &Action{
		ActionThreshold:  req.ActionThreshold,
		ActionType:       req.ActionType,
		ApprovalModel:    req.ApprovalModel,
		BudgetName:       req.BudgetName,
		Definition:       req.Definition,
		ExecutionRoleArn: req.ExecutionRoleArn,
		NotificationType: req.NotificationType,
		Subscribers:      req.Subscribers,
	}

	if err := validateActionCommon(action, false); err != nil {
		return nil, err
	}

	if err := validateDefinition(req.ActionType, req.Definition); err != nil {
		return nil, err
	}

	if err := validateTags(req.ResourceTags); err != nil {
		return nil, err
	}

	created, err := s.storage.CreateAction(action, req.ResourceTags)
	if err != nil {
		return nil, err
	}

	return &CreateBudgetActionResponse{AccountID: req.AccountID, ActionID: created.ActionID, BudgetName: created.BudgetName}, nil
}

// updateBudgetAction implements the UpdateBudgetAction API.
func (s *Service) updateBudgetAction(req *UpdateBudgetActionRequest) (*UpdateBudgetActionResponse, error) {
	if err := validateActionKey(req.BudgetName, req.ActionID); err != nil {
		return nil, err
	}

	patch := &Action{
		ActionThreshold:  req.ActionThreshold,
		ApprovalModel:    req.ApprovalModel,
		Definition:       req.Definition,
		ExecutionRoleArn: req.ExecutionRoleArn,
		NotificationType: req.NotificationType,
		Subscribers:      req.Subscribers,
	}

	if err := validateActionCommon(patch, true); err != nil {
		return nil, err
	}

	oldAction, newAction, err := s.storage.UpdateAction(req.BudgetName, req.ActionID, patch)
	if err != nil {
		return nil, err
	}

	return &UpdateBudgetActionResponse{AccountID: req.AccountID, BudgetName: req.BudgetName, NewAction: newAction, OldAction: oldAction}, nil
}

// deleteBudgetAction implements the DeleteBudgetAction API.
func (s *Service) deleteBudgetAction(req *BudgetActionRequest) (*BudgetActionResponse, error) {
	if err := validateActionKey(req.BudgetName, req.ActionID); err != nil {
		return nil, err
	}

	deleted, err := s.storage.DeleteAction(req.BudgetName, req.ActionID)
	if err != nil {
		return nil, err
	}

	return &BudgetActionResponse{AccountID: req.AccountID, Action: deleted, BudgetName: req.BudgetName}, nil
}

// describeBudgetAction implements the DescribeBudgetAction API.
func (s *Service) describeBudgetAction(req *BudgetActionRequest) (*BudgetActionResponse, error) {
	if err := validateActionKey(req.BudgetName, req.ActionID); err != nil {
		return nil, err
	}

	action, err := s.storage.GetAction(req.BudgetName, req.ActionID)
	if err != nil {
		return nil, err
	}

	return &BudgetActionResponse{AccountID: req.AccountID, Action: action, BudgetName: req.BudgetName}, nil
}

// describeBudgetActionsForBudget implements the DescribeBudgetActionsForBudget API.
func (s *Service) describeBudgetActionsForBudget(req *DescribeBudgetActionsForBudgetRequest) (*DescribeBudgetActionsResponse, error) {
	if err := validateBudgetName(req.BudgetName); err != nil {
		return nil, err
	}

	pageSize, err := validateMaxResults(req.MaxResults, defaultPageSize, maxPageSize)
	if err != nil {
		return nil, err
	}

	actions, lerr := s.storage.ListBudgetActions(req.BudgetName)
	if lerr != nil {
		return nil, lerr
	}

	page, next, err := paginate(actions, pageSize, req.NextToken)
	if err != nil {
		return nil, err
	}

	return &DescribeBudgetActionsResponse{Actions: page, NextToken: next}, nil
}

// describeBudgetActionsForAccount implements the DescribeBudgetActionsForAccount API.
func (s *Service) describeBudgetActionsForAccount(req *DescribeBudgetActionsForAccountRequest) (*DescribeBudgetActionsResponse, error) {
	pageSize, err := validateMaxResults(req.MaxResults, defaultPageSize, maxPageSize)
	if err != nil {
		return nil, err
	}

	if err := validateFilterMetrics(req.Metrics); err != nil {
		return nil, err
	}

	page, next, err := paginate(s.storage.ListAccountActions(req.Metrics), pageSize, req.NextToken)
	if err != nil {
		return nil, err
	}

	return &DescribeBudgetActionsResponse{Actions: page, NextToken: next}, nil
}

// describeBudgetActionHistories implements the DescribeBudgetActionHistories API.
func (s *Service) describeBudgetActionHistories(req *DescribeBudgetActionHistoriesRequest) (*DescribeBudgetActionHistoriesResponse, error) {
	if err := validateActionKey(req.BudgetName, req.ActionID); err != nil {
		return nil, err
	}

	pageSize, err := validateMaxResults(req.MaxResults, defaultPageSize, maxPageSize)
	if err != nil {
		return nil, err
	}

	if err := validateRequestPeriod(req.TimePeriod); err != nil {
		return nil, err
	}

	histories, lerr := s.storage.ListActionHistories(req.BudgetName, req.ActionID)
	if lerr != nil {
		return nil, lerr
	}

	page, next, err := paginate(filterHistories(histories, req.TimePeriod), pageSize, req.NextToken)
	if err != nil {
		return nil, err
	}

	return &DescribeBudgetActionHistoriesResponse{ActionHistories: page, NextToken: next}, nil
}

// validateRequestPeriod checks the optional TimePeriod filter of a request.
func validateRequestPeriod(tp *TimePeriod) *Error {
	if tp != nil && tp.Start != nil && tp.End != nil && *tp.Start >= *tp.End {
		return invalidParameter("TimePeriod Start must be before End")
	}

	return nil
}

// filterHistories keeps the entries whose timestamp lies in tp.
func filterHistories(histories []ActionHistory, tp *TimePeriod) []ActionHistory {
	if tp == nil {
		return histories
	}

	out := make([]ActionHistory, 0, len(histories))

	for _, h := range histories {
		if (tp.Start == nil || h.Timestamp >= *tp.Start) && (tp.End == nil || h.Timestamp <= *tp.End) {
			out = append(out, h)
		}
	}

	return out
}

// executeBudgetAction implements the ExecuteBudgetAction API.
//
// The execution is accepted even when its effect fails; the failure is
// reported through the status and history of the action.
func (s *Service) executeBudgetAction(ctx context.Context, req *ExecuteBudgetActionRequest) (*ExecuteBudgetActionResponse, error) {
	if err := validateActionKey(req.BudgetName, req.ActionID); err != nil {
		return nil, err
	}

	if err := checkEnum("ExecutionType", req.ExecutionType, executionTypes); err != nil {
		return nil, err
	}

	execution, err := s.storage.BeginExecution(req.BudgetName, req.ActionID, req.ExecutionType)
	if err != nil {
		return nil, err
	}

	// The effect runs outside the storage lock because it takes the locks of
	// other services.
	effectErr := s.runEffect(context.WithoutCancel(ctx), execution.effect, execution.action)

	s.storage.FinishExecution(execution, effectErr)

	return &ExecuteBudgetActionResponse{
		AccountID:     req.AccountID,
		ActionID:      req.ActionID,
		BudgetName:    req.BudgetName,
		ExecutionType: req.ExecutionType,
	}, nil
}
