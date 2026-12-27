package batch

import (
	"encoding/base64"
	"slices"
	"strings"
)

// maxPageSize is the largest page the Describe operations return, and the size used when maxResults is not set.
const maxPageSize = 100

// listScope identifies a list and the names it is filtered to, ignoring their order and repetition.
func listScope(list string, names []string) string {
	return list + " " + strings.Join(slices.Compact(slices.Sorted(slices.Values(names))), ",")
}

// pageOf returns the page of items the request asks for, in name order, and the token of the following one.
//
// A token carries the scope and the next name: it is refused for another scope
// and stays valid when the item it names is deleted.
func pageOf[T any](items []T, name func(T) string, scope string, maxResults *int32, token string) ([]T, string, error) {
	size := maxPageSize
	if maxResults != nil {
		size = int(*maxResults)
	}

	if size < 1 || size > maxPageSize {
		return nil, "", &Error{Code: errInvalidRequest, Message: "maxResults must be between 1 and 100"}
	}

	slices.SortFunc(items, func(a, b T) int { return strings.Compare(name(a), name(b)) })
	// A request may name an item more than once.
	items = slices.CompactFunc(items, func(a, b T) bool { return name(a) == name(b) })

	if token != "" {
		data, err := base64.URLEncoding.DecodeString(token)

		next, ok := strings.CutPrefix(string(data), scope+"\n")
		if err != nil || !ok {
			return nil, "", &Error{Code: errInvalidRequest, Message: "Invalid nextToken"}
		}

		start, _ := slices.BinarySearchFunc(items, next, func(item T, next string) int {
			return strings.Compare(name(item), next)
		})
		items = items[start:]
	}

	if size >= len(items) {
		return items, "", nil
	}

	return items[:size], base64.URLEncoding.EncodeToString([]byte(scope + "\n" + name(items[size]))), nil
}
