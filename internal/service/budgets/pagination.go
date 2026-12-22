package budgets

import (
	"encoding/base64"
	"strconv"
	"strings"
)

// Page sizes: the default and maximum MaxResults of each paginated operation.
const (
	defaultPageSize        = 100
	maxPageSize            = 100
	defaultBudgetsPageSize = 100
	maxBudgetsPageSize     = 1000
	defaultAccountNotifs   = 50
	maxAccountNotifs       = 1000
	defaultSpendPageSize   = 100
	maxSpendPageSize       = 1000

	// tokenPrefix tags the offset a NextToken resumes from.
	tokenPrefix = "budgets-offset:"
)

// paginate returns the page of items that token points at and the token of
// the following page, or "" when items is exhausted.
func paginate[T any](items []T, pageSize int, token string) ([]T, string, *Error) {
	offset, err := decodeToken(token, len(items))
	if err != nil {
		return nil, "", err
	}

	end := min(offset+pageSize, len(items))
	next := ""

	if end < len(items) {
		next = encodeToken(end)
	}

	return items[offset:end], next, nil
}

func encodeToken(offset int) string {
	return base64.RawURLEncoding.EncodeToString([]byte(tokenPrefix + strconv.Itoa(offset)))
}

// decodeToken parses a NextToken; an empty token starts at the beginning.
func decodeToken(token string, total int) (int, *Error) {
	if token == "" {
		return 0, nil
	}

	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		return 0, newError(errInvalidNextToken, "The pagination token is invalid")
	}

	value, found := strings.CutPrefix(string(raw), tokenPrefix)

	offset, convErr := strconv.Atoi(value)
	if !found || convErr != nil || offset < 0 || offset > total {
		return 0, newError(errInvalidNextToken, "The pagination token is invalid")
	}

	return offset, nil
}
