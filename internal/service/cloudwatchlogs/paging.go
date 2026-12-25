package cloudwatchlogs

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

const (
	// cursorForward and cursorBackward are the directions a token reads in.
	cursorForward  = "f"
	cursorBackward = "b"

	invalidNextTokenMessage = "The specified nextToken is invalid."
)

// eventKey is the place of an event in the order events are listed in: by
// timestamp, then by stream, then by the order of arrival in the stream.
type eventKey struct {
	timestamp int64
	stream    string
	index     int
}

// beforeAllEvents is a key that every event follows.
var beforeAllEvents = eventKey{index: -1}

func (k eventKey) compare(other eventKey) int {
	return cmp.Or(
		cmp.Compare(k.timestamp, other.timestamp),
		strings.Compare(k.stream, other.stream),
		cmp.Compare(k.index, other.index),
	)
}

// keyedEvent is a stored event with its place in the order.
type keyedEvent struct {
	key   eventKey
	event *LogEvent
}

// eventCursor is what a token of GetLogEvents and FilterLogEvents names: the
// events after a key, or the ones before it.
//
// It names a place rather than an event, so it stays valid while events are
// added around it.
type eventCursor struct {
	direction string
	key       eventKey
}

// String returns the token of the cursor. The stream comes last, as its name is
// the only part that can hold anything.
func (c eventCursor) String() string {
	return fmt.Sprintf("%s/%d:%d:%s", c.direction, c.key.timestamp, c.key.index, c.key.stream)
}

// parseEventCursor reads a token that eventCursor.String returned. An empty
// token is the zero cursor, which has no direction.
func parseEventCursor(token string) (eventCursor, error) {
	if token == "" {
		return eventCursor{}, nil
	}

	invalid := &LogsError{Code: errInvalidParameter, Message: invalidNextTokenMessage}
	direction, place, _ := strings.Cut(token, "/")
	parts := strings.SplitN(place, ":", 3)

	if (direction != cursorForward && direction != cursorBackward) || len(parts) != 3 {
		return eventCursor{}, invalid
	}

	timestamp, timestampErr := strconv.ParseInt(parts[0], 10, 64)
	index, indexErr := strconv.Atoi(parts[1])

	if timestampErr != nil || indexErr != nil {
		return eventCursor{}, invalid
	}

	return eventCursor{direction: direction, key: eventKey{timestamp: timestamp, stream: parts[2], index: index}}, nil
}

// eventPageSize returns the page size of a request for events. Without a limit
// it is the largest one.
func eventPageSize(limit *int32) (int, error) {
	if limit == nil {
		return maxLimit, nil
	}

	if *limit < 1 || *limit > maxLimit {
		return 0, &LogsError{
			Code:    errInvalidParameter,
			Message: fmt.Sprintf("limit must be between 1 and %d", maxLimit),
		}
	}

	return int(*limit), nil
}

// sortEvents puts events in the order of their keys.
func sortEvents(events []keyedEvent) {
	slices.SortFunc(events, func(a, b keyedEvent) int { return a.key.compare(b.key) })
}

// eventsFrom returns the index of the first of the sorted events that does not
// precede key, and whether that event is at key.
func eventsFrom(events []keyedEvent, key eventKey) (int, bool) {
	return slices.BinarySearchFunc(events, key, func(e keyedEvent, k eventKey) int { return e.key.compare(k) })
}

// eventsAfter returns the sorted events that follow key.
func eventsAfter(events []keyedEvent, key eventKey) []keyedEvent {
	i, found := eventsFrom(events, key)
	if found {
		i++
	}

	return events[i:]
}

// logEventsPage returns the sorted events a GetLogEvents request reads: from the
// place its cursor names, or without one from the head or the tail.
func logEventsPage(events []keyedEvent, cursor eventCursor, fromHead bool, limit int) []keyedEvent {
	if cursor.direction == cursorForward {
		events = eventsAfter(events, cursor.key)
	}

	if cursor.direction == cursorBackward {
		end, _ := eventsFrom(events, cursor.key)
		events = events[:end]
	}

	if cursor.direction == cursorForward || (cursor.direction == "" && fromHead) {
		return events[:min(limit, len(events))]
	}

	return events[max(len(events)-limit, 0):]
}

// logEventsTokens returns the forward and backward tokens of a page that cursor
// led to. A page without events returns the token that was passed in, which is
// how a caller sees it has reached that end of the stream.
func logEventsTokens(page []keyedEvent, cursor eventCursor) (forwardToken, backwardToken string) {
	forward := eventCursor{direction: cursorForward, key: beforeAllEvents}
	backward := eventCursor{direction: cursorBackward, key: beforeAllEvents}

	switch {
	case len(page) > 0:
		forward.key = page[len(page)-1].key
		backward.key = page[0].key
	case cursor.direction == cursorForward:
		forward.key = cursor.key
		backward.key = cursor.key
		backward.key.index++
	case cursor.direction == cursorBackward:
		forward.key = cursor.key
		forward.key.index--
		backward.key = cursor.key
	}

	return forward.String(), backward.String()
}
