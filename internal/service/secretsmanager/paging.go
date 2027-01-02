package secretsmanager

import (
	"encoding/base64"
	"slices"
	"strings"
	"time"
)

const (
	pageTokenPrefix  = "kumo-after:"
	errInvalidCursor = "The NextToken value is invalid."
)

// pageCursor is where an item stands in a listing: the time the listing is
// ordered by, zero for a listing by name, and the name that breaks ties.
type pageCursor struct {
	at   time.Time
	name string
}

// pageOrder is the order of a listing.
type pageOrder[T any] struct {
	cursor     func(T) pageCursor
	descending bool
}

// compare compares two positions in the order.
func (o pageOrder[T]) compare(a, b pageCursor) int {
	c := a.at.Compare(b.at)
	if c == 0 {
		c = strings.Compare(a.name, b.name)
	}

	if o.descending {
		return -c
	}

	return c
}

// paginate sorts items and returns the page that follows the position the token
// holds, and the token of the next page, which is empty on the last one.
//
// A token holds the position of the item its page ended with rather than a
// count, so that items leaving the listing do not make the next page skip any.
func paginate[T any](items []T, order pageOrder[T], maxResults int, token string) (page []T, next string, err error) {
	slices.SortFunc(items, func(a, b T) int { return order.compare(order.cursor(a), order.cursor(b)) })

	start := 0

	if token != "" {
		after, err := decodePageToken(token)
		if err != nil {
			return nil, "", err
		}

		start = slices.IndexFunc(items, func(item T) bool { return order.compare(order.cursor(item), after) > 0 })
		if start < 0 {
			start = len(items)
		}
	}

	end := min(start+maxResults, len(items))

	if end < len(items) {
		next = encodePageToken(order.cursor(items[end-1]))
	}

	return items[start:end], next, nil
}

// encodePageToken returns the opaque token that resumes a listing after the
// position.
func encodePageToken(after pageCursor) string {
	return base64.RawURLEncoding.EncodeToString(
		[]byte(pageTokenPrefix + after.at.Format(time.RFC3339Nano) + "|" + after.name))
}

// decodePageToken returns the position a token resumes after.
func decodePageToken(token string) (pageCursor, error) {
	invalid := newError(errInvalidNextToken, errInvalidCursor)

	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		return pageCursor{}, invalid
	}

	position, found := strings.CutPrefix(string(raw), pageTokenPrefix)
	if !found {
		return pageCursor{}, invalid
	}

	stamp, name, found := strings.Cut(position, "|")

	at, err := time.Parse(time.RFC3339Nano, stamp)
	if !found || err != nil {
		return pageCursor{}, invalid
	}

	return pageCursor{at: at, name: name}, nil
}
