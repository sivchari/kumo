package sfn

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// The page sizes Step Functions documents for its list operations.
const (
	defaultPageSize = 100
	maxPageSize     = 1000
)

// A token is the scope of the listing that issued it, followed by the position
// of the last item returned, written as "number/id".
const tokenScopeLen = 16

const errInvalidToken = "InvalidToken"

// position is where an item stands in a list: by a number (a time or an event
// ID), then by an ID that tells items with the same number apart.
type position struct {
	number int64
	id     string
}

// listing is how one list operation orders its items. scope holds the operation
// and every argument that selects or orders them, so that a token is refused by
// any other listing.
type listing[T any] struct {
	position   func(T) position
	scope      []string
	descending bool
}

// page sorts items in place and returns the page that follows token, with the
// token of the page after it when there is one.
//
// A token names the position of the last item returned rather than its index,
// so the next page starts at the right place after items have been deleted.
func (l listing[T]) page(items []T, maxResults int32, token string) ([]T, string, error) {
	slices.SortFunc(items, func(a, b T) int { return l.compare(l.position(a), l.position(b)) })

	if token != "" {
		after, err := l.decodeToken(token)
		if err != nil {
			return nil, "", err
		}

		items = items[sort.Search(len(items), func(i int) bool { return l.compare(l.position(items[i]), after) > 0 }):]
	}

	size := int(maxResults)
	if size <= 0 {
		size = defaultPageSize
	}

	if len(items) <= size {
		return items, "", nil
	}

	return items[:size], l.encodeToken(l.position(items[size-1])), nil
}

func (l listing[T]) compare(a, b position) int {
	order := cmp.Or(cmp.Compare(a.number, b.number), strings.Compare(a.id, b.id))
	if l.descending {
		return -order
	}

	return order
}

// scopeHash has a fixed length, which keeps a token within its documented 1024
// characters however long the ARNs are.
func (l listing[T]) scopeHash() []byte {
	sum := sha256.Sum256([]byte(strings.Join(l.scope, "\x00")))

	return sum[:tokenScopeLen]
}

func (l listing[T]) encodeToken(last position) string {
	return base64.RawURLEncoding.EncodeToString(fmt.Appendf(l.scopeHash(), "%d/%s", last.number, last.id))
}

func (l listing[T]) decodeToken(token string) (position, error) {
	invalid := &ServiceError{Code: errInvalidToken, Message: "The provided token is not valid."}

	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		return position{}, invalid
	}

	rest, ok := bytes.CutPrefix(raw, l.scopeHash())
	if !ok {
		return position{}, invalid
	}

	digits, id, ok := strings.Cut(string(rest), "/")
	if !ok {
		return position{}, invalid
	}

	number, err := strconv.ParseInt(digits, 10, 64)
	if err != nil {
		return position{}, invalid
	}

	return position{number: number, id: id}, nil
}

// checkMaxResults writes a ValidationException and returns false when
// maxResults is outside the documented range.
func checkMaxResults(w http.ResponseWriter, maxResults int32) bool {
	var constraint string

	switch {
	case maxResults < 0:
		constraint = "greater than or equal to 0"
	case maxResults > maxPageSize:
		constraint = fmt.Sprintf("less than or equal to %d", maxPageSize)
	default:
		return true
	}

	writeError(w, "ValidationException", fmt.Sprintf(
		"1 validation error detected: Value '%d' at 'maxResults' failed to satisfy constraint: Member must have value %s",
		maxResults, constraint), http.StatusBadRequest)

	return false
}
