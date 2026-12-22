package eventbridge

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// Documented limits of the delivery settings of a target.
const (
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

// validateTarget returns an error naming the first invalid delivery setting.
func validateTarget(t *TargetInput) error {
	if p := t.SQSParameters; p != nil && utf8.RuneCountInString(p.MessageGroupID) > maxMessageGroupIDLength {
		return fmt.Errorf("SqsParameters.MessageGroupId (maximum length %d)", maxMessageGroupIDLength)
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
