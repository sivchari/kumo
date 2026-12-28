package cloudwatchlogs

import (
	"cmp"
	"fmt"
	"slices"
	"time"
)

// How far from now PutLogEvents accepts an event.
const (
	maxEventAge  = 14 * 24 * time.Hour
	maxEventLead = 2 * time.Hour
)

// Limits of a PutLogEvents batch.
const (
	maxBatchEvents = 10000
	maxBatchBytes  = 1048576
	// eventOverheadBytes is what an event counts for beside its message.
	eventOverheadBytes = 26
	// maxBatchSpan is how far apart the accepted events of a batch can be.
	maxBatchSpan = 24 * time.Hour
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

// validateSpan reports a chronological batch that spans more than PutLogEvents
// allows. Only the events it accepts count, so validateBatch does not check it.
func validateSpan(accepted []InputLogEvent) error {
	if len(accepted) > 0 && accepted[len(accepted)-1].Timestamp-accepted[0].Timestamp > maxBatchSpan.Milliseconds() {
		return invalidParameter("The batch of log events in a single PutLogEvents request cannot span more than 24 hours.")
	}

	return nil
}

// acceptedEvents returns the events of a chronological batch that PutLogEvents
// stores at now, and what it says about the others, or nil when it stores all.
// An event is rejected when it is too new, too old, or older than the retention
// period of its group.
func acceptedEvents(events []InputLogEvent, retentionInDays *int32, now time.Time) ([]InputLogEvent, *RejectedLogEventsInfo) {
	tooNew := eventsBefore(events, now.Add(maxEventLead).UnixMilli()+1)
	tooOld := eventsBefore(events, now.Add(-maxEventAge).UnixMilli())
	expired := 0

	if retentionInDays != nil && *retentionInDays > 0 {
		expired = eventsBefore(events, now.UTC().AddDate(0, 0, -int(*retentionInDays)).UnixMilli())
	}

	accepted := events[max(tooOld, expired):tooNew]
	if len(accepted) == len(events) {
		return accepted, nil
	}

	info := &RejectedLogEventsInfo{}

	if tooNew < len(events) {
		info.TooNewLogEventStartIndex = eventIndex(tooNew)
	}

	if tooOld > 0 {
		info.TooOldLogEventEndIndex = eventIndex(tooOld)
	}

	if expired > 0 {
		info.ExpiredLogEventEndIndex = eventIndex(expired)
	}

	return accepted, info
}

// eventsBefore returns how many of the chronological events are older than the
// timestamp.
func eventsBefore(events []InputLogEvent, timestamp int64) int {
	i, _ := slices.BinarySearchFunc(events, timestamp, func(event InputLogEvent, t int64) int {
		return cmp.Compare(event.Timestamp, t)
	})

	return i
}

// eventIndex returns an index into a batch, which maxBatchEvents bounds, as the
// response holds it.
func eventIndex(i int) *int32 {
	var index int32

	if i >= 0 && i <= maxBatchEvents {
		index = int32(i)
	}

	return &index
}

// invalidParameter returns an InvalidParameterException.
func invalidParameter(format string, args ...any) *LogsError {
	return &LogsError{Code: errInvalidParameter, Message: fmt.Sprintf(format, args...)}
}
