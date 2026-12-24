package cloudwatchlogs

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
)

const orderByLastEventTime = "LastEventTime"

// logStreamOrder is the order DescribeLogStreams lists streams in.
//
// Streams with the same last event time are ordered by name, so that every
// stream has one place in the order. A next token describes such a place, and
// stays valid when the stream it was made from is deleted.
type logStreamOrder struct {
	byEventTime bool
	descending  bool
}

// logStreamPosition is what an order compares of a stream.
type logStreamPosition struct {
	lastEventTime int64
	name          string
}

func newLogStreamOrder(orderBy string, descending *bool) logStreamOrder {
	return logStreamOrder{
		byEventTime: orderBy == orderByLastEventTime,
		descending:  descending != nil && *descending,
	}
}

func (o logStreamOrder) compare(a, b logStreamPosition) int {
	result := 0
	if o.byEventTime {
		result = cmp.Compare(a.lastEventTime, b.lastEventTime)
	}

	if result == 0 {
		result = strings.Compare(a.name, b.name)
	}

	if o.descending {
		return -result
	}

	return result
}

func (o logStreamOrder) sort(streams []LogStreamResponse) {
	slices.SortFunc(streams, func(a, b LogStreamResponse) int {
		return o.compare(positionOf(&a), positionOf(&b))
	})
}

// token returns the next token of the page that starts at the stream.
//
// Ordered by name it is the name. Ordered by last event time it is the time and
// the name, which a colon separates as stream names cannot hold one.
func (o logStreamOrder) token(stream *LogStreamResponse) string {
	if !o.byEventTime {
		return stream.LogStreamName
	}

	position := positionOf(stream)

	return strconv.FormatInt(position.lastEventTime, 10) + ":" + position.name
}

// startIndex returns where the page of nextToken starts in the sorted streams.
// A token the order cannot read selects the first page.
func (o logStreamOrder) startIndex(streams []LogStreamResponse, nextToken string) int {
	target := logStreamPosition{name: nextToken}

	if o.byEventTime {
		lastEventTime, name, _ := strings.Cut(nextToken, ":")

		parsed, err := strconv.ParseInt(lastEventTime, 10, 64)
		if err != nil {
			return 0
		}

		target = logStreamPosition{lastEventTime: parsed, name: name}
	} else if nextToken == "" {
		return 0
	}

	index, _ := slices.BinarySearchFunc(streams, target, func(stream LogStreamResponse, target logStreamPosition) int {
		return o.compare(positionOf(&stream), target)
	})

	return index
}

func positionOf(stream *LogStreamResponse) logStreamPosition {
	position := logStreamPosition{name: stream.LogStreamName}
	if stream.LastEventTimestamp != nil {
		position.lastEventTime = *stream.LastEventTimestamp
	}

	return position
}
