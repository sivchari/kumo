package ram

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// maxPageSize is the largest and the default page of every list operation.
const maxPageSize = 500

// PageRequest is the part of the input of a list operation that selects a page.
type PageRequest struct {
	MaxResults *int   `json:"maxResults,omitempty"`
	NextToken  string `json:"nextToken,omitempty"`
}

// take returns the page the request asks for and removes it from the request,
// leaving the arguments that name the listing.
func (p *PageRequest) take() PageRequest {
	taken := *p
	*p = PageRequest{}

	return taken
}

// listed is an item of a list with the key that orders it, which is unique in
// the list and does not change while the item exists.
type listed[T any] struct {
	key  string
	item T
}

// cursor is what a nextToken carries: the listing it continues and the key of
// the last item returned.
type cursor struct {
	Listing string `json:"listing"`
	After   string `json:"after"`
}

// listingID names what a token is issued for: an operation and its arguments.
func listingID(operation string, arguments any) (string, *Error) {
	data, err := json.Marshal(arguments)
	if err != nil {
		return "", newError(errInvalidParameter, "The request cannot be encoded.")
	}

	sum := sha256.Sum256(fmt.Appendf(nil, "%s\x00%s", operation, data))

	return hex.EncodeToString(sum[:8]), nil
}

// paginate returns the page of items, in the order of their keys and never
// nil, and the token of the following page, or "" when there is none. A token
// stays usable when the item it names is gone.
func paginate[T any](items []listed[T], listing string, p PageRequest) ([]T, string, *Error) {
	size := maxPageSize
	if p.MaxResults != nil {
		size = *p.MaxResults
	}

	if size < 1 || size > maxPageSize {
		return nil, "", newError(errInvalidParameter, "maxResults must be between 1 and %d", maxPageSize)
	}

	after, err := decodeToken(p.NextToken, listing)
	if err != nil {
		return nil, "", err
	}

	slices.SortFunc(items, func(a, b listed[T]) int { return strings.Compare(a.key, b.key) })

	start, found := slices.BinarySearchFunc(items, after, func(entry listed[T], key string) int {
		return strings.Compare(entry.key, key)
	})
	if found {
		start++
	}

	end := min(start+size, len(items))
	out := make([]T, 0, end-start)

	for _, entry := range items[start:end] {
		out = append(out, entry.item)
	}

	if end == len(items) {
		return out, "", nil
	}

	return out, encodeToken(cursor{Listing: listing, After: items[end-1].key}), nil
}

func encodeToken(c cursor) string {
	// Marshaling two strings cannot fail.
	data, _ := json.Marshal(c)

	return base64.RawURLEncoding.EncodeToString(data)
}

// decodeToken returns the key a nextToken of the listing continues after; an
// empty token starts at the beginning.
func decodeToken(token, listing string) (string, *Error) {
	if token == "" {
		return "", nil
	}

	var c cursor

	data, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || json.Unmarshal(data, &c) != nil || c.Listing != listing || c.After == "" {
		return "", newError(errInvalidNextToken, "The pagination token is not valid.")
	}

	return c.After, nil
}
