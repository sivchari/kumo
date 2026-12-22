package budgets

import (
	"math"
	"regexp"

	"github.com/sivchari/kumo/internal/service"
)

// Action statuses.
const (
	statusStandby             = "STANDBY"
	statusPending             = "PENDING"
	statusExecutionInProgress = "EXECUTION_IN_PROGRESS"
	statusExecutionSuccess    = "EXECUTION_SUCCESS"
	statusExecutionFailure    = "EXECUTION_FAILURE"
	statusReverseInProgress   = "REVERSE_IN_PROGRESS"
	statusReverseSuccess      = "REVERSE_SUCCESS"
	statusReverseFailure      = "REVERSE_FAILURE"
	statusResetInProgress     = "RESET_IN_PROGRESS"
	statusResetFailure        = "RESET_FAILURE"
)

// Execution types of ExecuteBudgetAction.
const (
	executionApprove = "APPROVE_BUDGET_ACTION"
	executionRetry   = "RETRY_BUDGET_ACTION"
	executionReverse = "REVERSE_BUDGET_ACTION"
	executionReset   = "RESET_BUDGET_ACTION"
)

// Action history event types.
const (
	eventSystem        = "SYSTEM"
	eventCreateAction  = "CREATE_ACTION"
	eventUpdateAction  = "UPDATE_ACTION"
	eventExecuteAction = "EXECUTE_ACTION"
)

var executionTypes = setOf(executionApprove, executionRetry, executionReverse, executionReset)

// effect is what an execution does to the resources an action targets.
type effect int

const (
	effectNone effect = iota
	effectApply
	effectReverse
)

// executionTransition describes how ExecuteBudgetAction moves an action
// between statuses: it stays in inProgress while effect runs and ends in
// succeeded or failed.
type executionTransition struct {
	inProgress string
	succeeded  string
	failed     string
	effect     effect
	from       map[string]struct{}
}

// executionTransitions maps an ExecutionType to its state machine steps.
//
// Approve and Retry run the action, Reverse undoes a successful run and Reset
// returns a reversed or failed action to STANDBY so that it can trigger again.
// Approve is also accepted from STANDBY because kumo has no spend data that
// could ever move an action to PENDING by itself.
var executionTransitions = map[string][]executionTransition{
	executionApprove: {
		{statusExecutionInProgress, statusExecutionSuccess, statusExecutionFailure, effectApply, setOf(statusPending, statusStandby)},
	},
	executionRetry: {
		{statusExecutionInProgress, statusExecutionSuccess, statusExecutionFailure, effectApply, setOf(statusExecutionFailure)},
		{statusReverseInProgress, statusReverseSuccess, statusReverseFailure, effectReverse, setOf(statusReverseFailure)},
	},
	executionReverse: {
		{statusReverseInProgress, statusReverseSuccess, statusReverseFailure, effectReverse, setOf(statusExecutionSuccess)},
	},
	executionReset: {
		{statusResetInProgress, statusStandby, statusResetFailure, effectNone, setOf(
			statusExecutionFailure, statusReverseSuccess, statusReverseFailure, statusResetFailure,
		)},
	},
}

// interruptedStatuses maps each transient status to the failure an execution
// ends in when kumo stops before finishing it.
var interruptedStatuses = map[string]string{
	statusExecutionInProgress: statusExecutionFailure,
	statusReverseInProgress:   statusReverseFailure,
	statusResetInProgress:     statusResetFailure,
}

// isInProgress reports whether status is a transient status during which the
// action is locked.
func isInProgress(status string) bool {
	_, ok := interruptedStatuses[status]

	return ok
}

// findTransition returns the step ExecuteBudgetAction takes for the current
// status, or the error AWS returns when the action cannot be executed that way.
func findTransition(status, executionType string) (executionTransition, *Error) {
	if isInProgress(status) {
		return executionTransition{}, inProgressLocked(status)
	}

	for _, tr := range executionTransitions[executionType] {
		if _, ok := tr.from[status]; ok {
			return tr, nil
		}
	}

	return executionTransition{}, invalidParameter("ExecutionType %s is not allowed while the action is in status %s", executionType, status)
}

// validateActionCommon checks the fields shared by CreateBudgetAction and
// UpdateBudgetAction; empty optional fields are skipped when update is true.
func validateActionCommon(a *Action, update bool) *Error {
	if a.ActionThreshold != nil || !update {
		if err := validateActionThreshold(a.ActionThreshold); err != nil {
			return err
		}
	}

	if a.ApprovalModel != "" || !update {
		if err := checkEnum("ApprovalModel", a.ApprovalModel, approvalModels); err != nil {
			return err
		}
	}

	if a.NotificationType != "" || !update {
		if err := checkEnum("NotificationType", a.NotificationType, notificationTypes); err != nil {
			return err
		}
	}

	if a.ExecutionRoleArn != "" || !update {
		if err := validateExecutionRole(a.ExecutionRoleArn); err != nil {
			return err
		}
	}

	if a.Subscribers != nil || !update {
		return validateSubscribers(a.Subscribers)
	}

	return nil
}

func validateActionThreshold(t *ActionThreshold) *Error {
	if t == nil || t.ActionThresholdValue == nil {
		return invalidParameter("ActionThreshold is required")
	}

	if err := checkEnum("ActionThresholdType", t.ActionThresholdType, thresholdTypes); err != nil {
		return err
	}

	if v := *t.ActionThresholdValue; math.IsNaN(v) || v < 0 || v > maxNotificationValue {
		return invalidParameter("ActionThresholdValue must be between 0 and %d", int64(maxNotificationValue))
	}

	return nil
}

// validateExecutionRole checks the role ARN and that it lives in the same
// account as the action.
func validateExecutionRole(arn string) *Error {
	const minLength, maxLength = 32, 618

	m := roleARNPattern.FindStringSubmatch(arn)
	if m == nil || len(arn) < minLength || len(arn) > maxLength {
		return invalidParameter("ExecutionRoleArn %q is not a valid IAM role ARN", arn)
	}

	if m[2] != service.AccountID() {
		return invalidParameter("ExecutionRoleArn must be in the same account as the budget action")
	}

	return nil
}

// validateActionBudget checks that b can carry an action of actionType:
// actions belong to cost and usage budgets, and BLOCK_SERVICE further needs a
// cost budget measured by one of the contracted metrics.
func validateActionBudget(b *Budget, actionType string) *Error {
	if b.BudgetType != budgetTypeCost && b.BudgetType != budgetTypeUsage {
		return invalidParameter("Actions are supported for COST and USAGE budgets only")
	}

	if actionType == actionTypeBlockService && (b.BudgetType != budgetTypeCost || !usesContractedMetric(b)) {
		return invalidParameter("%s requires a COST budget using PublicOnDemandCost or EstimatedContractedCost", actionTypeBlockService)
	}

	return nil
}

// validateDefinition checks that exactly the definition matching actionType
// is present and well formed.
func validateDefinition(actionType string, d *Definition) *Error {
	if err := checkEnum("ActionType", actionType, actionTypes); err != nil {
		return err
	}

	if d == nil {
		return invalidParameter("Definition is required")
	}

	present := map[string]bool{
		actionTypeIAM:          d.IamActionDefinition != nil,
		actionTypeSCP:          d.ScpActionDefinition != nil,
		actionTypeSSM:          d.SsmActionDefinition != nil,
		actionTypeBlockService: d.BlockServiceActionDefinition != nil,
	}

	for typ, ok := range present {
		if ok != (typ == actionType) {
			return invalidParameter("Definition must contain exactly the definition for ActionType %s", actionType)
		}
	}

	switch actionType {
	case actionTypeIAM:
		return validateIAMDefinition(d.IamActionDefinition)
	case actionTypeSCP:
		return validateSCPDefinition(d.ScpActionDefinition)
	case actionTypeSSM:
		return validateSSMDefinition(d.SsmActionDefinition)
	default:
		return checkEnum("BlockServiceActionDefinition Service", d.BlockServiceActionDefinition.Service, setOf(blockedServiceBedrock))
	}
}

// listRule is the constraint on each entry of a definition's ID or name list.
type listRule struct {
	pattern   *regexp.Regexp
	minLength int
	maxLength int
}

var (
	groupNameRule  = listRule{pattern: iamNamePattern, minLength: 1, maxLength: 640}
	roleNameRule   = listRule{pattern: iamNamePattern, minLength: 1, maxLength: 576}
	targetIDRule   = listRule{pattern: targetIDRegexp, minLength: 12, maxLength: 68}
	instanceIDRule = listRule{pattern: instanceIDExpr, minLength: 1, maxLength: 63}
)

func validateIAMDefinition(d *IamActionDefinition) *Error {
	const minLength, maxLength = 25, 684

	if len(d.PolicyArn) < minLength || len(d.PolicyArn) > maxLength || !policyARNRegex.MatchString(d.PolicyArn) {
		return invalidParameter("PolicyArn %q is not a valid IAM policy ARN", d.PolicyArn)
	}

	if len(d.Roles)+len(d.Groups)+len(d.Users) == 0 {
		return invalidParameter("At least one role, group or user is required")
	}

	if err := validateNameList("Roles", d.Roles, roleNameRule); err != nil {
		return err
	}

	if err := validateNameList("Groups", d.Groups, groupNameRule); err != nil {
		return err
	}

	return validateNameList("Users", d.Users, roleNameRule)
}

func validateSCPDefinition(d *ScpActionDefinition) *Error {
	if !scpPolicyRegex.MatchString(d.PolicyID) {
		return invalidParameter("PolicyId %q is not a valid SCP policy ID", d.PolicyID)
	}

	if d.TargetIDs == nil {
		return invalidParameter("TargetIds is required")
	}

	return validateNameList("TargetIds", d.TargetIDs, targetIDRule)
}

func validateSSMDefinition(d *SsmActionDefinition) *Error {
	const minRegion, maxRegion = 9, 20

	if err := checkEnum("ActionSubType", d.ActionSubType, ssmSubTypes); err != nil {
		return err
	}

	if len(d.Region) < minRegion || len(d.Region) > maxRegion || !regionPattern.MatchString(d.Region) {
		return invalidParameter("Region %q is not a valid Region", d.Region)
	}

	if d.InstanceIDs == nil {
		return invalidParameter("InstanceIds is required")
	}

	return validateNameList("InstanceIds", d.InstanceIDs, instanceIDRule)
}

// validateNameList checks a list that may be omitted but, when present, holds
// 1 to maxDefinitionEntities entries that satisfy rule.
func validateNameList(name string, list []string, rule listRule) *Error {
	if list != nil && (len(list) < 1 || len(list) > maxDefinitionEntities) {
		return invalidParameter("%s must contain between 1 and %d entries", name, maxDefinitionEntities)
	}

	for _, v := range list {
		if len(v) < rule.minLength || len(v) > rule.maxLength || !rule.pattern.MatchString(v) {
			return invalidParameter("%s entry %q is not valid", name, v)
		}
	}

	return nil
}
