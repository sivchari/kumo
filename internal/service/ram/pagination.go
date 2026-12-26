package ram

import (
	"encoding/base64"
	"strconv"
	"strings"
)

const (
	// maxPageSize is the largest and the default page of every list operation.
	maxPageSize = 500
	tokenPrefix = "ram-offset:"
)

// page is the part of a list that a request asks for.
type page struct {
	maxResults *int
	token      string
}

// paginate returns the requested page of items, never nil, and the token of
// the following page, or "" when there is none.
func paginate[T any](items []T, p page) ([]T, string, *Error) {
	size := maxPageSize
	if p.maxResults != nil {
		size = *p.maxResults
	}

	if size < 1 || size > maxPageSize {
		return nil, "", newError(errInvalidMaxResults, "maxResults must be between 1 and %d", maxPageSize)
	}

	offset, err := decodeToken(p.token, len(items))
	if err != nil {
		return nil, "", err
	}

	end := min(offset+size, len(items))
	next := ""

	if end < len(items) {
		next = encodeToken(end)
	}

	return append([]T{}, items[offset:end]...), next, nil
}

func encodeToken(offset int) string {
	return base64.RawURLEncoding.EncodeToString([]byte(tokenPrefix + strconv.Itoa(offset)))
}

// decodeToken parses a nextToken; an empty token starts at the beginning.
func decodeToken(token string, total int) (int, *Error) {
	if token == "" {
		return 0, nil
	}

	raw, err := base64.RawURLEncoding.DecodeString(token)
	value, found := strings.CutPrefix(string(raw), tokenPrefix)
	offset, convErr := strconv.Atoi(value)

	if err != nil || !found || convErr != nil || offset < 0 || offset > total {
		return 0, newError(errInvalidNextToken, "The pagination token is not valid.")
	}

	return offset, nil
}
