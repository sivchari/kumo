package eventbridge

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

var targetIDPattern = regexp.MustCompile(`^[.\-_A-Za-z0-9]{1,64}$`)

// Documented limits of targets and their delivery settings.
const (
	// maxTargetEntries bounds the targets of one PutTargets or RemoveTargets.
	maxTargetEntries        = 10
	maxTargetsPerRule       = 5
	maxTargetARNLength      = 1600
	maxInputPathLength      = 256
	maxMessageGroupIDLength = 100

	minRetryAttempts   = 0
	maxRetryAttempts   = 185
	minEventAgeSeconds = 60
	maxEventAgeSeconds = 86400
)

// validateTargets checks the input and delivery settings of a PutTargets
// request, so that an invalid entry rejects the request before any target is
// stored.
func validateTargets(targets []TargetInput) error {
	if err := validateEntryCount("targets", len(targets)); err != nil {
		return err
	}

	for i := range targets {
		// The wording is the one AWS returns; the documentation only says the
		// three settings are mutually exclusive.
		if inputSettings(&targets[i]) > 1 {
			return &ServiceError{
				Code:    errInvalidParameter,
				Message: "Only one of Input, InputPath, or InputTransformer must be provided for target " + targets[i].ID,
			}
		}

		if err := validateTarget(&targets[i]); err != nil {
			return &ServiceError{
				Code:    errInvalidParameter,
				Message: fmt.Sprintf("Parameter %s of target %s is not valid.", err, targets[i].ID),
			}
		}
	}

	return nil
}

// inputSettings returns how many of the mutually exclusive Input, InputPath
// and InputTransformer a target sets.
func inputSettings(t *TargetInput) int {
	n := 0

	for _, set := range []bool{t.Input != "", t.InputPath != "", t.InputTransformer != nil} {
		if set {
			n++
		}
	}

	return n
}

// validateEntryCount checks how many entries the list member of a request has.
func validateEntryCount(member string, count int) error {
	if count >= 1 && count <= maxTargetEntries {
		return nil
	}

	return &ServiceError{
		Code: errInvalidParameter,
		Message: fmt.Sprintf("1 validation error detected: Value at '%s' failed to satisfy constraint: "+
			"Member must have length between 1 and %d", member, maxTargetEntries),
	}
}

// checkTargetsPerRule refuses a request that would leave a rule with more
// targets than it may have. An entry with the ID of an existing target
// replaces it.
func checkTargetsPerRule(existing []*Target, entries []TargetInput) error {
	ids := make(map[string]bool, len(existing)+len(entries))
	for _, target := range existing {
		ids[target.ID] = true
	}

	for i := range entries {
		ids[entries[i].ID] = true
	}

	if len(ids) > maxTargetsPerRule {
		return &ServiceError{Code: errLimitExceeded, Message: "The requested resource exceeds the maximum number allowed."}
	}

	return nil
}

// validateDestination returns an error naming the first invalid member that
// says where a target is and what it receives.
func validateDestination(t *TargetInput) error {
	var member string

	switch {
	case !targetIDPattern.MatchString(t.ID):
		member = "Id"
	case t.Arn == "" || len(t.Arn) > maxTargetARNLength:
		member = "Arn"
	case t.Input != "" && !json.Valid([]byte(t.Input)):
		member = "Input"
	case t.InputPath != "" && (!strings.HasPrefix(t.InputPath, "$") || len(t.InputPath) > maxInputPathLength):
		member = "InputPath"
	default:
		return nil
	}

	return errors.New(member)
}

// validateTarget returns an error naming the first invalid setting.
func validateTarget(t *TargetInput) error {
	if err := validateDestination(t); err != nil {
		return err
	}

	if p := t.SQSParameters; p != nil && utf8.RuneCountInString(p.MessageGroupID) > maxMessageGroupIDLength {
		return fmt.Errorf("SqsParameters.MessageGroupId (maximum length %d)", maxMessageGroupIDLength)
	}

	if err := validateKinesisParameters(t.KinesisParameters); err != nil {
		return err
	}

	if c := t.DeadLetterConfig; c != nil && c.Arn != "" && !isStandardQueueArn(c.Arn) {
		return fmt.Errorf("DeadLetterConfig.Arn (%s is not the ARN of a standard SQS queue)", c.Arn)
	}

	return validateRetryPolicy(t.RetryPolicy)
}

// validateRetryPolicy checks a retry policy against its documented ranges.
func validateRetryPolicy(p *RetryPolicy) error {
	if p == nil {
		return nil
	}

	if n := p.MaximumRetryAttempts; n != nil && (*n < minRetryAttempts || *n > maxRetryAttempts) {
		return fmt.Errorf("RetryPolicy.MaximumRetryAttempts (%d is outside %d-%d)", *n, minRetryAttempts, maxRetryAttempts)
	}

	if n := p.MaximumEventAgeInSeconds; n != nil && (*n < minEventAgeSeconds || *n > maxEventAgeSeconds) {
		return fmt.Errorf("RetryPolicy.MaximumEventAgeInSeconds (%d is outside %d-%d)", *n, minEventAgeSeconds, maxEventAgeSeconds)
	}

	return nil
}

// isStandardQueueArn reports whether arn names a standard SQS queue, the only
// kind EventBridge accepts as a dead-letter queue.
func isStandardQueueArn(arn string) bool {
	parts := strings.Split(arn, ":")

	return len(parts) == sqsARNSegments &&
		parts[0] == arnScheme &&
		parts[arnServiceIndex] == "sqs" &&
		parts[sqsARNSegments-1] != "" &&
		!strings.HasSuffix(parts[sqsARNSegments-1], ".fifo")
}
