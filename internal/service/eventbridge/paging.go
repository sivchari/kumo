package eventbridge

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/http"
	"slices"
	"strings"
)

// maxPageLimit is the largest Limit of a list operation, and the size of a page
// without one.
const maxPageLimit = 100

// A token is the scope of the listing that issued it, followed by the name of
// the last item returned.
const tokenScopeLen = 16

const errInvalidToken = "InvalidToken"

// pageByName sorts items by their unique names and returns the page that
// follows token, with the token of the page after it when there is one. scope
// holds the operation and every argument that selects items, so that a token is
// refused by any other listing.
//
// A token names the last item returned rather than its index, so the next page
// starts at the right place after items have been added or removed.
func pageByName[T any](
	items []T, name func(T) string, limit int32, token string, scope ...string,
) ([]T, string, error) {
	slices.SortFunc(items, func(a, b T) int { return strings.Compare(name(a), name(b)) })

	sum := sha256.Sum256([]byte(strings.Join(scope, "\x00")))
	issuedFor := sum[:tokenScopeLen]

	if token != "" {
		raw, err := base64.RawURLEncoding.DecodeString(token)
		last, ok := bytes.CutPrefix(raw, issuedFor)

		if err != nil || !ok {
			return nil, "", &ServiceError{Code: errInvalidToken, Message: "Parameter NextToken is not valid."}
		}

		start, found := slices.BinarySearchFunc(items, string(last), func(item T, target string) int {
			return strings.Compare(name(item), target)
		})
		if found {
			start++
		}

		items = items[start:]
	}

	size := int(limit)
	if size <= 0 {
		size = maxPageLimit
	}

	if len(items) <= size {
		return items, "", nil
	}

	next := base64.RawURLEncoding.EncodeToString(append(issuedFor, name(items[size-1])...))

	return items[:size], next, nil
}

// pageLimit returns the Limit of a request, or 0 without one. For a value
// outside the documented range it writes a ValidationException and reports
// false.
func pageLimit(w http.ResponseWriter, limit *int32) (int32, bool) {
	if limit == nil {
		return 0, true
	}

	var constraint string

	switch {
	case *limit < 1:
		constraint = "greater than or equal to 1"
	case *limit > maxPageLimit:
		constraint = fmt.Sprintf("less than or equal to %d", maxPageLimit)
	default:
		return *limit, true
	}

	writeError(w, "ValidationException", fmt.Sprintf(
		"1 validation error detected: Value '%d' at 'limit' failed to satisfy constraint: Member must have value %s",
		*limit, constraint), http.StatusBadRequest)

	return 0, false
}
