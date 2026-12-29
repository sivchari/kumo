package scheduler

import (
	"regexp"
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/sivchari/kumo/internal/scheduleexpr"
)

// Documented limits of a schedule.
const (
	maxExpressionLength  = 256
	maxTimezoneLength    = 50
	maxDescriptionLength = 512
	maxTargetARNLength   = 1600
	minWindowMinutes     = 1
	maxWindowMinutes     = 1440
	minEventAgeSeconds   = 60
	maxEventAgeSeconds   = 86400
	minRetryAttempts     = 0
	maxRetryAttempts     = 185
)

var (
	clientTokenPattern = regexp.MustCompile(`^[-_a-zA-Z0-9]{1,64}$`)
	roleARNPattern     = regexp.MustCompile(`^arn:aws[a-z-]*:iam::\d{12}:role/[\w+=,.@/-]+$`)
)

// validateSchedule checks the members that CreateSchedule and UpdateSchedule
// share.
func validateSchedule(req *CreateScheduleRequest) error {
	if err := requireMembers(req); err != nil {
		return err
	}

	if err := validateTiming(req); err != nil {
		return err
	}

	if err := validateSettings(req); err != nil {
		return err
	}

	return validateTarget(req.Target)
}

func requireMembers(req *CreateScheduleRequest) error {
	var missing string

	switch {
	case req.ScheduleExpression == "":
		missing = "ScheduleExpression"
	case req.FlexibleTimeWindow == nil:
		missing = "FlexibleTimeWindow"
	case req.Target == nil:
		missing = "Target"
	default:
		return nil
	}

	return &Error{Code: errValidationException, Message: missing + " is required"}
}

// validateTiming checks the members that say when a schedule runs.
func validateTiming(req *CreateScheduleRequest) error {
	expr := req.ScheduleExpression
	known := scheduleexpr.Rate(expr, false) || scheduleexpr.At(expr) || scheduleexpr.Cron(expr)

	if !known || len(expr) > maxExpressionLength {
		return invalidParam("ScheduleExpression", expr)
	}

	if zone := req.ScheduleExpressionTimezone; !knownTimezone(zone) {
		return invalidParam("ScheduleExpressionTimezone", zone)
	}

	window := req.FlexibleTimeWindow
	if window.Mode != FlexibleTimeWindowOff && window.Mode != FlexibleTimeWindowFlexible {
		return invalidParam("FlexibleTimeWindow.Mode", window.Mode)
	}

	return checkRange("FlexibleTimeWindow.MaximumWindowInMinutes", window.MaximumWindowInMinutes, minWindowMinutes, maxWindowMinutes)
}

// knownTimezone reports whether zone is absent or names a zone of the IANA time
// zone database.
func knownTimezone(zone string) bool {
	// "Local" is Go's name for the zone of the host, not a zone of the database.
	if len(zone) > maxTimezoneLength || zone == "Local" {
		return false
	}

	_, err := time.LoadLocation(zone)

	return err == nil
}

func validateSettings(req *CreateScheduleRequest) error {
	if state := req.State; state != "" && state != StateEnabled && state != StateDisabled {
		return invalidParam("State", state)
	}

	if action := req.ActionAfterCompletion; action != "" && action != ActionNone && action != ActionDelete {
		return invalidParam("ActionAfterCompletion", action)
	}

	if utf8.RuneCountInString(req.Description) > maxDescriptionLength {
		return invalidParam("Description", req.Description)
	}

	return validateClientToken(req.ClientToken)
}

// validateClientToken checks a token that may be absent.
func validateClientToken(token string) error {
	if token != "" && !clientTokenPattern.MatchString(token) {
		return invalidParam("ClientToken", token)
	}

	return nil
}

func validateTarget(target *Target) error {
	if target.Arn == "" || len(target.Arn) > maxTargetARNLength {
		return invalidParam("Target.Arn", target.Arn)
	}

	if !roleARNPattern.MatchString(target.RoleArn) || len(target.RoleArn) > maxTargetARNLength {
		return invalidParam("Target.RoleArn", target.RoleArn)
	}

	policy := target.RetryPolicy
	if policy == nil {
		return nil
	}

	if err := checkRange("RetryPolicy.MaximumEventAgeInSeconds", policy.MaximumEventAgeInSeconds, minEventAgeSeconds, maxEventAgeSeconds); err != nil {
		return err
	}

	return checkRange("RetryPolicy.MaximumRetryAttempts", policy.MaximumRetryAttempts, minRetryAttempts, maxRetryAttempts)
}

// checkRange checks that an optional number is between lowest and highest.
func checkRange(member string, value *int32, lowest, highest int32) error {
	if value == nil || (*value >= lowest && *value <= highest) {
		return nil
	}

	return invalidParam(member, strconv.Itoa(int(*value)))
}
