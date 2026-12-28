package sqs

import "fmt"

// How many messages one ReceiveMessage returns.
const (
	defaultReceiveCount = 1
	maxReceiveCount     = 10
)

const (
	reasonReceiveCountRange      = "Must be between 1 and 10, if provided."
	reasonReceiveVisibilityRange = "Must be between 0 and 43200, if provided."
	reasonChangedVisibilityRange = "VisibilityTimeout must be an integer between 0 and 43200."
)

// receiveCount returns how many messages the request asks for.
func receiveCount(req *ReceiveMessageRequest) (int, error) {
	if seconds := req.VisibilityTimeout; seconds != nil && (*seconds < 0 || *seconds > maxVisibilityTimeout) {
		return 0, outOfRangeError("VisibilityTimeout", *seconds, reasonReceiveVisibilityRange)
	}

	count := req.MaxNumberOfMessages
	if count == nil {
		return defaultReceiveCount, nil
	}

	if *count < 1 || *count > maxReceiveCount {
		return 0, outOfRangeError("MaxNumberOfMessages", *count, reasonReceiveCountRange)
	}

	return *count, nil
}

func outOfRangeError(parameter string, value int, reason string) *QueueError {
	return &QueueError{
		Code:    errCodeInvalidParameterValue,
		Message: fmt.Sprintf("Value %d for parameter %s is invalid. Reason: %s", value, parameter, reason),
	}
}
