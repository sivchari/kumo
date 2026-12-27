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
	if maxResults == nil {
		return 0, nil
	}

	if *maxResults < 1 || *maxResults > maxPageSize {
		return 0, &Error{Code: errInvalidInput, Message: fmt.Sprintf("MaxResults must be between 1 and %d", maxPageSize)}
	}

	return *maxResults, nil
}

// pageOf returns up to size of the items whose keys start with prefix, in key
// order, and the token of the following page, which is empty on the last one.
//
// A token names the list and the key the page starts at, so it still works once
// that item is deleted, and a token of another list is refused.
func pageOf[T any](items map[string]T, list, prefix string, size int32, token string) ([]T, string, error) {
	if size <= 0 {
		size = maxPageSize
	}

	keys := slices.DeleteFunc(slices.Sorted(maps.Keys(items)), func(key string) bool {
		return !strings.HasPrefix(key, prefix)
	})

	start := 0

	if token != "" {
		data, err := base64.URLEncoding.DecodeString(token)
		from, ok := strings.CutPrefix(string(data), list+":")

		if err != nil || !ok || !strings.HasPrefix(from, prefix) {
			return nil, "", &Error{Code: errInvalidInput, Message: "Invalid NextToken"}
		}

		start, _ = slices.BinarySearch(keys, from)
	}

	end := min(start+int(size), len(keys))
	page := make([]T, 0, end-start)

	for _, key := range keys[start:end] {
		page = append(page, items[key])
	}

	if end == len(keys) {
		return page, "", nil
	}

	return page, base64.URLEncoding.EncodeToString([]byte(list + ":" + keys[end])), nil
}
