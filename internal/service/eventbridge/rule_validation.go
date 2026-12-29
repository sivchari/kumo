package eventbridge

import (
	"fmt"
	"regexp"

	"github.com/sivchari/kumo/internal/scheduleexpr"
)

const maxBusNameLength = 256

// The names EventBridge accepts. Only a partner event bus may hold "/".
var (
	ruleNamePattern       = regexp.MustCompile(`^[.\-_A-Za-z0-9]{1,64}$`)
	busNamePattern        = regexp.MustCompile(`^[.\-_A-Za-z0-9]+$`)
	partnerBusNamePattern = regexp.MustCompile(`^aws\.partner(/[.\-_A-Za-z0-9]+){2,}$`)
)

// validateBusName checks the name of a new event bus. eventSource is the
// partner event source of a partner event bus, whose name it must be.
func validateBusName(name, eventSource string) error {
	valid := busNamePattern.MatchString(name)
	if eventSource != "" {
		valid = name == eventSource && partnerBusNamePattern.MatchString(name)
	}

	if !valid || len(name) > maxBusNameLength {
		return invalidName(name, busNamePattern)
	}

	return nil
}

func invalidName(name string, pattern *regexp.Regexp) error {
	return &ServiceError{
		Code: errInvalidParameter,
		Message: fmt.Sprintf("1 validation error detected: Value '%s' at 'name' failed to satisfy constraint: "+
			"Member must satisfy regular expression pattern: %s", name, pattern),
	}
}

// validateRule checks the members of a PutRule request for a rule of the bus
// named bus.
func validateRule(req *PutRuleRequest, bus string) error {
	if !ruleNamePattern.MatchString(req.Name) {
		return invalidName(req.Name, ruleNamePattern)
	}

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
