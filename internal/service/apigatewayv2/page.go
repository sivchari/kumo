package apigatewayv2

import (
	"net/http"
	"strconv"
	"time"

	"github.com/sivchari/kumo/internal/service"
)

// listPage returns the items a list request asks for with maxResults and
// nextToken, in the order of key, and the token of the following page. Without
// maxResults all items are returned. It answers the request itself and reports
// false when either parameter cannot be read.
// https://docs.aws.amazon.com/apigatewayv2/latest/api-reference/apis.html
func listPage[T any](w http.ResponseWriter, r *http.Request, items []T, key func(T) string) ([]T, string, bool) {
	query := r.URL.Query()
	limit := 0

	if v := query.Get("maxResults"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			writeError(w, errBadRequest, "Invalid maxResults", http.StatusBadRequest)

			return nil, "", false
		}

		limit = n
	}

	page, next, err := service.Page(items, key, limit, query.Get("nextToken"))
	if err != nil {
		writeError(w, errBadRequest, "Invalid nextToken", http.StatusBadRequest)

		return nil, "", false
	}

	return page, next, true
}

// createdKey orders what was created first before what was created later.
func createdKey(created time.Time, id string) string {
	return created.UTC().Format("20060102T150405.000000000") + "/" + id
}
