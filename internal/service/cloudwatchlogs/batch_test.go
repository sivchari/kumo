package cloudwatchlogs

import (
	"strings"
	"testing"
)

func TestValidateSpan_Accepted(t *testing.T) {
	t.Parallel()

	day := maxBatchSpan.Milliseconds()

	tests := []struct {
		name    string
		events  []InputLogEvent
		wantErr bool
	}{
		{name: "nothing accepted"},
		{name: "24 hours", events: []InputLogEvent{{Timestamp: 1}, {Timestamp: 1 + day}}},
		{name: "more than 24 hours", events: []InputLogEvent{{Timestamp: 1}, {Timestamp: 2 + day}}, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if err := validateSpan(tt.events); (err != nil) != tt.wantErr {
				t.Errorf("validateSpan() = %v, wantErr %t", err, tt.wantErr)
			}
		})
	}
}

func TestValidateBatch_Limits(t *testing.T) {
	t.Parallel()

	events := func(n, messageBytes int) []InputLogEvent {
		batch := make([]InputLogEvent, n)
		for i := range batch {
			batch[i] = InputLogEvent{Timestamp: int64(i), Message: strings.Repeat("a", messageBytes)}
		}

		return batch
	}

	const (
		// largest is the largest message a batch of one event can hold.
		largest  = maxBatchBytes - eventOverheadBytes
		tooLarge = "Upload batch too large"
	)

	tests := []struct {
		name    string
		events  []InputLogEvent
		wantErr string
	}{
		{name: "most events", events: events(maxBatchEvents, 1)},
		{name: "too many events", events: events(maxBatchEvents+1, 1), wantErr: "less than or equal to 10000"},
		{name: "most bytes", events: events(1, largest)},
		{name: "too many bytes", events: events(1, largest+1), wantErr: tooLarge},
		{name: "overhead counts for each event", events: events(2, largest/2), wantErr: tooLarge},
		{name: "bytes, not characters", events: []InputLogEvent{{Message: strings.Repeat("é", largest/2+1)}}, wantErr: tooLarge},
		{name: "equal timestamps", events: []InputLogEvent{{Timestamp: 1, Message: "a"}, {Timestamp: 1, Message: "b"}}},
		{name: "out of order", events: []InputLogEvent{{Timestamp: 2, Message: "a"}, {Timestamp: 1, Message: "b"}}, wantErr: "chronological order"},
		{name: "empty message", events: []InputLogEvent{{Timestamp: 1}}, wantErr: "logEvents.1.member.message"},
		{name: "negative timestamp", events: []InputLogEvent{{Timestamp: -1, Message: "a"}}, wantErr: "logEvents.1.member.timestamp"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := validateBatch(tt.events)

			switch {
			case tt.wantErr == "" && err != nil:
				t.Errorf("validateBatch() = %v, want nil", err)
			case tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)):
				t.Errorf("validateBatch() = %v, want an error with %q", err, tt.wantErr)
			}
		})
	}
}
