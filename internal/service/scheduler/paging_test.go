package scheduler

import (
	"slices"
	"testing"
)

func TestPageByKey_ResumesAfterTheLastKey(t *testing.T) {
	t.Parallel()

	name := func(s string) string { return s }

	first, token, err := pageByKey([]string{"c", "a", "b"}, name, listParams{maxResults: 2})
	if err != nil || !slices.Equal(first, []string{"a", "b"}) || token == "" {
		t.Fatalf("first page = %v, %q, %v", first, token, err)
	}

	// The last item of the first page is gone and another one has come.
	rest, next, err := pageByKey([]string{"d", "a", "c"}, name, listParams{maxResults: 2, nextToken: token})
	if err != nil || !slices.Equal(rest, []string{"c", "d"}) || next != "" {
		t.Errorf("second page = %v, %q, %v, want c and d", rest, next, err)
	}
}
