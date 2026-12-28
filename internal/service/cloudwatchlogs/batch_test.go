package cloudwatchlogs

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestAcceptedEvents_RejectedIndexes(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, time.June, 1, 12, 0, 0, 0, time.UTC)
	week := int32(7)

	const day = 24 * time.Hour

	tests := []struct {
		name      string
		ages      []time.Duration
		retention *int32
		want      []time.Duration
		rejected  string
	}{
		{name: "all accepted", ages: []time.Duration{maxEventAge, 0, -maxEventLead}, want: []time.Duration{maxEventAge, 0, -maxEventLead}},
		{name: "too old", ages: []time.Duration{maxEventAge + time.Millisecond, 0}, want: []time.Duration{0}, rejected: `{"tooOldLogEventEndIndex":1}`},
		{name: "too new", ages: []time.Duration{0, -maxEventLead - time.Millisecond}, want: []time.Duration{0}, rejected: `{"tooNewLogEventStartIndex":1}`},
		{name: "all too new", ages: []time.Duration{-3 * time.Hour}, rejected: `{"tooNewLogEventStartIndex":0}`},
		{name: "expired", ages: []time.Duration{8 * day, 6 * day}, retention: &week, want: []time.Duration{6 * day}, rejected: `{"expiredLogEventEndIndex":1}`},
		{name: "too old and expired", ages: []time.Duration{15 * day, 8 * day, 0}, retention: &week, want: []time.Duration{0}, rejected: `{"tooOldLogEventEndIndex":1,"expiredLogEventEndIndex":2}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			events := make([]InputLogEvent, len(tt.ages))
			for i, age := range tt.ages {
				events[i] = InputLogEvent{Timestamp: now.Add(-age).UnixMilli(), Message: "a"}
			}

			accepted, rejected := acceptedEvents(events, tt.retention, now)

			var got []time.Duration
			for _, event := range accepted {
				got = append(got, now.Sub(time.UnixMilli(event.Timestamp)))
			}

			if !slices.Equal(got, tt.want) {
				t.Errorf("accepted ages = %v, want %v", got, tt.want)
			}

			if info := rejectedJSON(t, rejected); info != tt.rejected {
				t.Errorf("rejected = %s, want %s", info, tt.rejected)
			}
		})
	}
}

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

// rejectedJSON returns the info as a response holds it, or "" without one.
func rejectedJSON(t *testing.T, info *RejectedLogEventsInfo) string {
	t.Helper()

	if info == nil {
		return ""
	}

	data, err := json.Marshal(info)
	if err != nil {
		t.Fatalf("failed to encode: %v", err)
	}

	return string(data)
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
