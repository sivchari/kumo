package glue

import (
	"encoding/base64"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// maxPageSize is the largest MaxResults GetDatabases and GetTables accept, and
// the page size of a request that names none.
const maxPageSize = 100

// pageSize returns the page size a request names, or zero when it names none.
func pageSize(maxResults *int32) (int32, error) {
	return pageSizeUpTo(maxResults, maxPageSize)
}

// pageSizeUpTo is pageSize for an operation whose MaxResults goes up to limit.
func pageSizeUpTo(maxResults *int32, limit int32) (int32, error) {
	if maxResults == nil {
		return 0, nil
	}

	if *maxResults < 1 || *maxResults > limit {
		return 0, &Error{Code: errInvalidInput, Message: fmt.Sprintf("MaxResults must be between 1 and %d", limit)}
	}

	return *maxResults, nil
}

// pageOf returns up to size of the items in name order, and the token of the
// following page, which is empty on the last one. items holds the whole list by
// name.
//
// A token names the list and the name the page starts at, so it still works once
// that item is deleted, and a token of another list is refused.
func pageOf[T any](items map[string]T, list string, size int32, token string) ([]T, string, error) {
	if size <= 0 {
		size = maxPageSize
	}

	names := slices.Sorted(maps.Keys(items))
	start := 0

	if token != "" {
		data, err := base64.URLEncoding.DecodeString(token)

		from, ok := strings.CutPrefix(string(data), list+"\n")
		if err != nil || !ok {
			return nil, "", &Error{Code: errInvalidInput, Message: "Invalid NextToken"}
		}

		start, _ = slices.BinarySearch(names, from)
	}

	end := min(start+int(size), len(names))
	page := make([]T, 0, end-start)

	for _, name := range names[start:end] {
		page = append(page, items[name])
	}

	if end == len(names) {
		return page, "", nil
	}

	return page, base64.URLEncoding.EncodeToString([]byte(list + "\n" + names[end])), nil
}
