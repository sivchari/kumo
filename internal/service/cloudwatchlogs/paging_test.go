package cloudwatchlogs

import (
	"strings"
	"testing"
)

func TestPages_BytesAndLimit(t *testing.T) {
	t.Parallel()

	// half fills half a page, with what an event counts for beside it.
	const half = maxPageBytes/2 - eventOverheadBytes

	events := func(messageBytes ...int) []keyedEvent {
		result := make([]keyedEvent, len(messageBytes))
		for i, size := range messageBytes {
			result[i] = keyedEvent{event: &LogEvent{Message: strings.Repeat("a", size)}}
		}

		return result
	}

	tests := []struct {
		name       string
		events     []keyedEvent
		limit      int
		head, tail int
	}{
		{name: "empty", limit: 10},
		{name: "limit", events: events(1, 1, 1), limit: 2, head: 2, tail: 2},
		{name: "a page exactly", events: events(half, half), limit: 10, head: 2, tail: 2},
		{name: "one byte over", events: events(half, half+1), limit: 10, head: 1, tail: 1},
		{name: "full from either end", events: events(half, half, half), limit: 10, head: 2, tail: 2},
		{name: "one event larger than a page", events: events(maxPageBytes + 1), limit: 10, head: 1, tail: 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := len(headPage(tt.events, tt.limit)); got != tt.head {
				t.Errorf("len(headPage()) = %d, want %d", got, tt.head)
			}

			if got := len(tailPage(tt.events, tt.limit)); got != tt.tail {
				t.Errorf("len(tailPage()) = %d, want %d", got, tt.tail)
			}
		})
	}
}
