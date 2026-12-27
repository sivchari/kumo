package eks

import (
	"encoding/base64"
	"slices"
	"strconv"
	"strings"
)

// maxPageSize is the largest page EKS lists return, and the size used when maxResults is not set.
const maxPageSize = 100

// pageSize returns the page size the maxResults query parameter asks for.
func pageSize(maxResults string) (int, error) {
	if maxResults == "" {
		return maxPageSize, nil
	}

	size, err := strconv.Atoi(maxResults)
	if err != nil || size < 1 || size > maxPageSize {
		return 0, &Error{Code: errInvalidParameter, Message: "maxResults must be between 1 and 100"}
	}

	return size, nil
}

// pageOf returns up to size of the sorted names, starting where token points,
// and the token of the following page.
// A token names its list and the next name, so it stays valid when that name is deleted.
func pageOf(names []string, list string, size int, token string) ([]string, string, error) {
	slices.Sort(names)

	if token != "" {
		data, err := base64.URLEncoding.DecodeString(token)

		next, ok := strings.CutPrefix(string(data), list+"\n")
		if err != nil || !ok {
			return nil, "", &Error{Code: errInvalidParameter, Message: "Invalid nextToken"}
		}

		start, _ := slices.BinarySearch(names, next)
		names = names[start:]
	}

	if size <= 0 || size >= len(names) {
		return names, "", nil
	}

	return names[:size], base64.URLEncoding.EncodeToString([]byte(list + "\n" + names[size])), nil
}
