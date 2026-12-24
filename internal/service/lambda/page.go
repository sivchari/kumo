package lambda

import (
	"slices"
	"strings"
)

// The most items one response of ListFunctions and ListEventSourceMappings
// holds, whatever MaxItems asks for.
const (
	maxFunctionsPerPage = 50
	maxMappingsPerPage  = 100
)

// pageAfter returns the items whose key sorts after marker, in key order, and
// the key of the last one when more remain.
//
// The marker is a position in the order, so it stays valid when its item is
// deleted. A limit below 1 or above maxPerPage selects maxPerPage.
func pageAfter[T any](items []T, key func(T) string, marker string, limit, maxPerPage int) ([]T, string) {
	if limit < 1 || limit > maxPerPage {
		limit = maxPerPage
	}

	rest := slices.DeleteFunc(items, func(item T) bool { return key(item) <= marker })
	slices.SortFunc(rest, func(a, b T) int { return strings.Compare(key(a), key(b)) })

	if len(rest) <= limit {
		return rest, ""
	}

	return rest[:limit], key(rest[limit-1])
}
