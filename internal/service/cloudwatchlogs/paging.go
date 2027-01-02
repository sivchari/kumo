package cloudwatchlogs

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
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

	// maxPageBytes is how much a page of events holds, each event counted as
	// in a PutLogEvents batch.
	maxPageBytes = 1048576

	// newestFirstSince is 2024-01-01T00:00:00Z in milliseconds.
	newestFirstSince = 1704067200000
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

// namesHash returns a short digest of names, to tell apart what was made for
// different ones.
func namesHash(names ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(names, "\x00")))

	return hex.EncodeToString(sum[:8])
}

// eventID identifies an event of a log group by its timestamp, its order of
// arrival in its stream, and the group and stream it is in.
func eventID(group string, key eventKey) string {
	return fmt.Sprintf("%d-%d-%s", key.timestamp, key.index, namesHash(group, key.stream))
}

// eventCursor is what a token of GetLogEvents and FilterLogEvents names: the
// events after a key, or the ones before it.
//
// It names a place rather than an event, so it stays valid while events are
// added around it. listing is the namesHash of the operation and of what it
// reads, so that a token is refused anywhere else.
type eventCursor struct {
	direction string
	listing   string
	key       eventKey
}

// String returns the token of the cursor. The stream comes last, as its name is
// the only part that can hold anything.
func (c eventCursor) String() string {
	return fmt.Sprintf("%s/%s/%d:%d:%s", c.direction, c.listing, c.key.timestamp, c.key.index, c.key.stream)
}

// parseEventCursor reads a token that eventCursor.String returned for listing.
// An empty token is the zero cursor, which has no direction.
func parseEventCursor(token, listing string) (eventCursor, error) {
	if token == "" {
		return eventCursor{}, nil
	}

	invalid := &LogsError{Code: errInvalidParameter, Message: invalidNextTokenMessage}
	direction, rest, _ := strings.Cut(token, "/")
	issuedFor, place, _ := strings.Cut(rest, "/")
	parts := strings.SplitN(place, ":", 3)

	if (direction != cursorForward && direction != cursorBackward) || issuedFor != listing || len(parts) != 3 {
		return eventCursor{}, invalid
	}

	timestamp, timestampErr := strconv.ParseInt(parts[0], 10, 64)
	index, indexErr := strconv.Atoi(parts[1])

	if timestampErr != nil || indexErr != nil {
		return eventCursor{}, invalid
	}

	key := eventKey{timestamp: timestamp, stream: parts[2], index: index}

	return eventCursor{direction: direction, listing: listing, key: key}, nil
}

// groupListing is the namesHash of what a DescribeLogGroups request lists, so
// that its token is refused with other filters.
func groupListing(req *DescribeLogGroupsRequest) string {
	return namesHash(slices.Concat(
		[]string{"DescribeLogGroups", req.LogGroupNamePrefix, req.LogGroupNamePattern, req.LogGroupClass},
		req.LogGroupIdentifiers,
	)...)
}

// parseGroupToken returns the name the page of a DescribeLogGroups token starts
// at. An empty token is the first page.
func parseGroupToken(token, listing string) (string, error) {
	if token == "" {
		return "", nil
	}

	issuedFor, first, _ := strings.Cut(token, "/")
	if issuedFor != listing || first == "" {
		return "", &LogsError{Code: errInvalidParameter, Message: invalidNextTokenMessage}
	}

	return first, nil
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
		return headPage(events, limit)
	}

	return tailPage(events, limit)
}

// headPage returns the page that the events start with: at most limit of them
// and at most maxPageBytes, but never none of them for its size.
func headPage(events []keyedEvent, limit int) []keyedEvent {
	size := 0

	for i := range min(limit, len(events)) {
		size += len(events[i].event.Message) + eventOverheadBytes
		if i > 0 && size > maxPageBytes {
			return events[:i]
		}
	}

	return events[:min(limit, len(events))]
}

// tailPage is headPage for the page that the events end with.
func tailPage(events []keyedEvent, limit int) []keyedEvent {
	size := 0
	first := max(len(events)-limit, 0)

	for i := len(events) - 1; i >= first; i-- {
		size += len(events[i].event.Message) + eventOverheadBytes
		if i < len(events)-1 && size > maxPageBytes {
			return events[i+1:]
		}
	}

	return events[first:]
}

// filterDirection returns the direction a FilterLogEvents request reads in: that
// of its token, or on the first request the one startFromHead asks for. AWS only
// lists the newest events first from newestFirstSince on.
func filterDirection(cursor eventCursor, startFromHead *bool, startTime *int64) (string, error) {
	if cursor.direction != "" {
		return cursor.direction, nil
	}

	if startFromHead == nil || *startFromHead {
		return cursorForward, nil
	}

	if startTime == nil || *startTime < newestFirstSince {
		return "", invalidParameter("startFromHead can be false only when startTime is on or after Jan 1, 2024.")
	}

	return cursorBackward, nil
}

// filterPage returns the page of a FilterLogEvents request, in the order it lists
// them, and the token of the page after it, or "" for the last page. The events
// must be sorted.
func filterPage(events []keyedEvent, cursor eventCursor, direction, listing string, limit int) ([]keyedEvent, string) {
	next := eventCursor{direction: direction, listing: listing}

	if direction == cursorForward {
		if cursor.direction != "" {
			events = eventsAfter(events, cursor.key)
		}

		page := headPage(events, limit)
		if len(page) == len(events) {
			return page, ""
		}

		next.key = page[len(page)-1].key

		return page, next.String()
	}

	if cursor.direction != "" {
		end, _ := eventsFrom(events, cursor.key)
		events = events[:end]
	}

	page := tailPage(events, limit)
	more := len(page) < len(events)
	slices.Reverse(page)

	if !more {
		return page, ""
	}

	next.key = page[len(page)-1].key

	return page, next.String()
}

// logEventsTokens returns the forward and backward tokens of a page that cursor
// led to. A page without events returns the token that was passed in, which is
// how a caller sees it has reached that end of the stream.
func logEventsTokens(page []keyedEvent, cursor eventCursor, listing string) (forwardToken, backwardToken string) {
	forward := eventCursor{direction: cursorForward, listing: listing, key: beforeAllEvents}
	backward := eventCursor{direction: cursorBackward, listing: listing, key: beforeAllEvents}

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
