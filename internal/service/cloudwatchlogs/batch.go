package cloudwatchlogs

import "fmt"

// Limits of a PutLogEvents batch.
const (
	maxBatchEvents = 10000
	maxBatchBytes  = 1048576
	// eventOverheadBytes is what an event counts for beside its message.
	eventOverheadBytes = 26
)

// validateBatch reports why PutLogEvents refuses a batch whole.
func validateBatch(events []InputLogEvent) error {
	if len(events) > maxBatchEvents {
		return invalidParameter("1 validation error detected: Value at 'logEvents' failed to satisfy constraint: Member must have length less than or equal to %d", maxBatchEvents)
	}

	var size, previous int64

	for i, event := range events {
		if event.Message == "" {
			return invalidParameter("1 validation error detected: Value at 'logEvents.%d.member.message' failed to satisfy constraint: Member must have length greater than or equal to 1", i+1)
		}

		if event.Timestamp < 0 {
			return invalidParameter("1 validation error detected: Value at 'logEvents.%d.member.timestamp' failed to satisfy constraint: Member must have value greater than or equal to 0", i+1)
		}

		if event.Timestamp < previous {
			return invalidParameter("Log events in a single PutLogEvents request must be in chronological order.")
		}

		previous = event.Timestamp
		size += int64(len(event.Message)) + eventOverheadBytes
	}

	if size > maxBatchBytes {
		return invalidParameter("Upload batch too large: %d bytes exceeds limit of %d", size, maxBatchBytes)
	}

	return nil
}

// invalidParameter returns an InvalidParameterException.
func invalidParameter(format string, args ...any) *LogsError {
	return &LogsError{Code: errInvalidParameter, Message: fmt.Sprintf(format, args...)}
}
