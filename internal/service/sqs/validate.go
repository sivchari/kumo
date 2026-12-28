package sqs

import (
	"fmt"
	"regexp"
)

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

// maxBatchEntries is how many entries one batch request takes.
const maxBatchEntries = 10

const (
	messageTooManyBatchEntries = "Maximum number of entries per request are 10"
	messageBatchIDsNotDistinct = "Two or more batch entries in the request have the same Id"
	messageInvalidBatchEntryID = "A batch entry id can only contain alphanumeric characters, hyphens and underscores. It can be at most 80 letters long."
)

var batchEntryIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,80}$`)

// validateBatch refuses a batch as a whole for the rules its entries have to
// meet together; emptyMessage answers a batch without entries.
func validateBatch(ids []string, emptyMessage string) error {
	if len(ids) == 0 {
		return &QueueError{Code: errCodeEmptyBatchRequest, Message: emptyMessage}
	}

	if len(ids) > maxBatchEntries {
		return &QueueError{Code: errCodeTooManyEntriesInBatch, Message: messageTooManyBatchEntries}
	}

	seen := make(map[string]struct{}, len(ids))

	for _, id := range ids {
		if !batchEntryIDPattern.MatchString(id) {
			return &QueueError{Code: errCodeInvalidBatchEntryID, Message: messageInvalidBatchEntryID}
		}

		if _, exists := seen[id]; exists {
			return &QueueError{Code: errCodeBatchEntryIDsNotDistinct, Message: messageBatchIDsNotDistinct}
		}

		seen[id] = struct{}{}
	}

	return nil
}

func (r *SendMessageBatchRequest) entryIDs() []string {
	ids := make([]string, len(r.Entries))
	for i := range r.Entries {
		ids[i] = r.Entries[i].ID
	}

	return ids
}

func (r *DeleteMessageBatchRequest) entryIDs() []string {
	ids := make([]string, len(r.Entries))
	for i := range r.Entries {
		ids[i] = r.Entries[i].ID
	}

	return ids
}

func (r *ChangeMessageVisibilityBatchRequest) entryIDs() []string {
	ids := make([]string, len(r.Entries))
	for i := range r.Entries {
		ids[i] = r.Entries[i].ID
	}

	return ids
}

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
