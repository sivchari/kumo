package sesv2

import (
	"encoding/base64"
	"slices"
	"strings"
)

// defaultPageSize is the length of a page when a request does not give one.
const defaultPageSize = 100

// Paginate returns the page of items that token starts, in the order of the
// names key gives, and the token of the page after it, which is empty on the
// last page. It sorts items in place. A token outlives the item it names.
func Paginate[T any](items []T, key func(T) string, token string, size int) ([]T, string, error) {
	slices.SortFunc(items, func(a, b T) int { return strings.Compare(key(a), key(b)) })

	if token != "" {
		last, err := base64.RawURLEncoding.DecodeString(token)
		if err != nil {
			return nil, "", &IdentityError{Code: errBadRequest, Message: "Invalid NextToken"}
		}

		start, found := slices.BinarySearchFunc(items, string(last), func(item T, name string) int {
			return strings.Compare(key(item), name)
		})
		if found {
			start++
		}

		items = items[start:]
	}

	if size <= 0 {
		size = defaultPageSize
	}

	if len(items) <= size {
		return items, "", nil
	}

	return items[:size], base64.RawURLEncoding.EncodeToString([]byte(key(items[size-1]))), nil
}
