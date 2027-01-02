package apigateway

import (
	"net/http"
	"strconv"
	"time"

	"github.com/sivchari/kumo/internal/service"
)

// The page sizes of the list operations of a REST API.
// https://docs.aws.amazon.com/apigateway/latest/api/API_GetResources.html
const (
	defaultPageLimit = 25
	maxPageLimit     = 500
)

// pageRequest returns the limit and position of a list request, the limit
// capped at what AWS returns in one page. It reports false for a limit that is
// no number.
func pageRequest(r *http.Request) (int32, string, bool) {
	query := r.URL.Query()
	limit := int32(defaultPageLimit)

	if v := query.Get("limit"); v != "" {
		n, err := strconv.ParseInt(v, 10, 32)
		if err != nil {
			return 0, "", false
		}

		if n > maxPageLimit {
			n = maxPageLimit
		}

		if n > 0 && n <= maxPageLimit {
			limit = int32(n)
		}
	}

	return limit, query.Get("position"), true
}

// pageOf returns one page of items in the order of key.
func pageOf[T any](items []T, key func(T) string, limit int32, position string) ([]T, string, error) {
	page, next, err := service.Page(items, key, int(limit), position)
	if err != nil {
		return nil, "", &ServiceError{Code: errBadRequest, Message: "Invalid position"}
	}

	return page, next, nil
}

// createdKey orders what was created first before what was created later.
func createdKey(created time.Time, id string) string {
	return created.UTC().Format("20060102T150405.000000000") + "/" + id
}
