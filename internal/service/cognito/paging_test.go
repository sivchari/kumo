package cognito

import (
	"errors"
	"fmt"
	"slices"
	"testing"
)

func TestPageByKey(t *testing.T) {
	t.Parallel()

	const listing = "list"

	page := func(limit int32, token, scope string, items ...string) ([]string, string, error) {
		return pageByKey(items, func(item string) string { return item }, limit, token, scope)
	}

	first, token, err := page(2, "", listing, "c", "a", "d")
	if err != nil || !slices.Equal(first, []string{"a", "c"}) || token == "" {
		t.Fatalf("first page = %v, %q, %v", first, token, err)
	}

	// The next page goes on after the last item returned, whether it is still
	// there or not.
	for reading, items := range map[string][]string{
		"unchanged":                 {"d", "c", "a"},
		"changed between the pages": {"d", "b"},
	} {
		rest, next, err := page(2, token, listing, items...)
		if err != nil || !slices.Equal(rest, []string{"d"}) || next != "" {
			t.Errorf("%s: second page = %v, %q, %v, want d only", reading, rest, next, err)
		}
	}

	for reading, request := range map[string]struct{ token, scope string }{
		"token of another listing": {token: token, scope: "other"},
		"not a token":              {token: "not-a-token", scope: listing},
	} {
		var refused *ServiceError
		if _, _, err := page(2, request.token, request.scope, "a"); !errors.As(err, &refused) ||
			refused.Code != errInvalidParameter {
			t.Errorf("%s: error = %v, want %s", reading, err, errInvalidParameter)
		}
	}

	many := make([]string, maxPageSize+1)
	for i := range many {
		many[i] = fmt.Sprintf("%03d", i)
	}

	if all, next, err := page(0, "", listing, many...); err != nil || len(all) != 60 || next == "" {
		t.Errorf("page without a limit has %d items, token %q, %v, want 60 and a token", len(all), next, err)
	}
}
