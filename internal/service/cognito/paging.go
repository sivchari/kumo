package cognito

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/http"
	"slices"
	"strings"
)

// The page sizes of ListUserPools, ListUserPoolClients and ListUsers. Cognito
// documents the maximum; the default is not documented.
const (
	defaultPageSize = 60
	maxPageSize     = 60
)

// A token is the scope of the listing that issued it, followed by the key of
// the last item returned.
const tokenScopeLen = 16

const msgInvalidToken = "Invalid pagination token."

// tokenScope identifies a listing by its operation and by every argument that
// selects its items.
func tokenScope(listing ...string) []byte {
	sum := sha256.Sum256([]byte(strings.Join(listing, "\x00")))

	return sum[:tokenScopeLen]
}

// pageByKey returns at most limit items that follow token in the order of key,
// and the token of the page after them. It sorts items in place.
//
// key must be unique. The token holds the last key returned, so it stays valid
// while items are added or deleted. A token that the listing did not issue is
// refused.
func pageByKey[T any](items []T, key func(T) string, limit int32, token string, listing ...string) ([]T, string, error) {
	slices.SortFunc(items, func(a, b T) int { return strings.Compare(key(a), key(b)) })

	if token != "" {
		raw, err := base64.RawURLEncoding.DecodeString(token)
		last, ok := bytes.CutPrefix(raw, tokenScope(listing...))

		if err != nil || !ok {
			return nil, "", &ServiceError{Code: errInvalidParameter, Message: msgInvalidToken}
		}

		start, found := slices.BinarySearchFunc(items, string(last), func(item T, last string) int {
			return strings.Compare(key(item), last)
		})
		if found {
			start++
		}

		items = items[start:]
	}

	if limit <= 0 {
		limit = defaultPageSize
	}

	if len(items) <= int(limit) {
		return items, "", nil
	}

	items = items[:limit]
	next := append(tokenScope(listing...), key(items[len(items)-1])...)

	return items, base64.RawURLEncoding.EncodeToString(next), nil
}

// pageSize returns the page size of a request, or 0 without one. For a value
// below minimum or above the documented maximum it writes
// InvalidParameterException and reports false.
func pageSize(w http.ResponseWriter, field string, value *int32, minimum int32) (int32, bool) {
	if value == nil {
		return 0, true
	}

	if *value < minimum || *value > maxPageSize {
		writeError(w, errInvalidParameter,
			fmt.Sprintf("%s must be between %d and %d", field, minimum, maxPageSize), http.StatusBadRequest)

		return 0, false
	}

	return *value, true
}
