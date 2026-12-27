package athena

import (
	"encoding/base64"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

const (
	// maxQueryExecutionPage is the largest MaxResults ListQueryExecutions
	// accepts, and the page size of a request that names none.
	maxQueryExecutionPage = 50
	// maxResultRowPage is the same for GetQueryResults.
	maxResultRowPage = 1000
)

// pageSize returns the page size a request names, or zero when it names none.
// lowest and highest bound what it may name.
func pageSize(maxResults *int32, lowest, highest int32) (int32, error) {
	if maxResults == nil {
		return 0, nil
	}

	if *maxResults < lowest || *maxResults > highest {
		return 0, &ServiceError{
			Code:    errInvalidRequestException,
			Message: fmt.Sprintf("MaxResults must be between %d and %d", lowest, highest),
		}
	}

	return *maxResults, nil
}

// encodeToken returns the NextToken of a page that starts at position in list.
func encodeToken(list, position string) string {
	return base64.URLEncoding.EncodeToString([]byte(list + "\n" + position))
}

// decodeToken returns the position a NextToken of list names, refusing one that
// is broken or of another list.
func decodeToken(list, token string) (string, error) {
	data, err := base64.URLEncoding.DecodeString(token)

	position, ok := strings.CutPrefix(string(data), list+"\n")
	if err != nil || !ok {
		return "", invalidToken()
	}

	return position, nil
}

func invalidToken() *ServiceError {
	return &ServiceError{Code: errInvalidRequestException, Message: "Invalid NextToken"}
}

// executionKey orders query executions, the newest first.
func executionKey(qe *QueryExecution) string {
	return fmt.Sprintf("%020d/%s", ^uint64(qe.Status.SubmissionDateTime.UnixNano()), qe.QueryExecutionID)
}

// executionPage returns the IDs of up to size executions of keys, which are
// sorted execution keys, and the token of the following page.
//
// A token names the key the page starts at, so it still works as executions
// come and go.
func executionPage(keys []string, list string, size int32, token string) ([]string, string, error) {
	if size <= 0 {
		size = maxQueryExecutionPage
	}

	start := 0

	if token != "" {
		from, err := decodeToken(list, token)
		if err != nil {
			return nil, "", err
		}

		start, _ = slices.BinarySearch(keys, from)
	}

	end := min(start+int(size), len(keys))
	ids := make([]string, 0, end-start)

	for _, key := range keys[start:end] {
		_, id, _ := strings.Cut(key, "/")
		ids = append(ids, id)
	}

	if end == len(keys) {
		return ids, "", nil
	}

	return ids, encodeToken(list, keys[end]), nil
}

// rowPage returns up to size rows of rs from where the token points, and the
// token of the following page.
func rowPage(rs *ResultSet, list string, size int32, token string) (*ResultSet, string, error) {
	if size <= 0 {
		size = maxResultRowPage
	}

	start := 0

	if token != "" {
		position, err := decodeToken(list, token)
		if err != nil {
			return nil, "", err
		}

		start, err = strconv.Atoi(position)
		if err != nil || start < 0 || start > len(rs.Rows) {
			return nil, "", invalidToken()
		}
	}

	end := min(start+int(size), len(rs.Rows))
	page := &ResultSet{Rows: rs.Rows[start:end], ResultSetMetadata: rs.ResultSetMetadata}

	if end == len(rs.Rows) {
		return page, "", nil
	}

	return page, encodeToken(list, strconv.Itoa(end)), nil
}
