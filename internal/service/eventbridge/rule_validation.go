package eventbridge

import "github.com/sivchari/kumo/internal/scheduleexpr"

// validateRule checks the members of a PutRule request for a rule of the bus
// named bus.
func validateRule(req *PutRuleRequest, bus string) error {
	if req.EventPattern == "" && req.ScheduleExpression == "" {
		return &ServiceError{Code: errInvalidParameter, Message: "Parameter(s) EventPattern or ScheduleExpression must be specified."}
	}

	if _, ok := ruleState(req.State); !ok {
		return &ServiceError{Code: errInvalidParameter, Message: "Parameter State is not valid."}
	}

	if err := validateSchedule(req.ScheduleExpression, bus); err != nil {
		return err
	}

	// A rule that only has a schedule has no pattern.
	if req.EventPattern == "" {
		return nil
	}

	return validateEventPattern(req.EventPattern)
}

// validateSchedule checks the schedule expression of a rule, which only a rule
// of the default bus may have.
func validateSchedule(expr, bus string) error {
	switch {
	case expr == "":
		return nil
	case bus != defaultEventBusName:
		return &ServiceError{Code: errInvalidParameter, Message: "ScheduleExpression is supported only on the default event bus."}
	case !scheduleexpr.Rate(expr, true) && !scheduleexpr.Cron(expr):
		return &ServiceError{Code: errInvalidParameter, Message: "Parameter ScheduleExpression is not valid."}
	default:
		return nil
	}
}

// ruleState returns the state a State of PutRule asks for, which is enabled
// for an empty one.
func ruleState(state string) (RuleState, bool) {
	switch requested := RuleState(state); requested {
	case "":
		return RuleStateEnabled, true
	case RuleStateEnabled, RuleStateDisabled, RuleStateEnabledWithCloudTrail:
		return requested, true
	default:
		return "", false
	}
}
