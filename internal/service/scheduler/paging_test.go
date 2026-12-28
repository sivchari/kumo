package scheduler

import (
	"errors"
	"net/url"
	"slices"
	"strings"
	"testing"
)

func TestParseListParams_Limits(t *testing.T) {
	t.Parallel()

	tests := []struct {
		query string
		valid bool
	}{
		{query: "", valid: true},
		{query: "MaxResults=1&NamePrefix=a.b-c_D9&NextToken=x", valid: true},
		{query: "MaxResults=100&NamePrefix=" + strings.Repeat("a", 64), valid: true},
		{query: "NextToken=" + strings.Repeat("a", 2048), valid: true},
		{query: "MaxResults=0"},
		{query: "MaxResults=101"},
		{query: "MaxResults=ten"},
		{query: "MaxResults="},
		{query: "NamePrefix="},
		{query: "NamePrefix=a%2Fb"},
		{query: "NamePrefix=" + strings.Repeat("a", 65)},
		{query: "NextToken="},
		{query: "NextToken=" + strings.Repeat("a", 2049)},
	}

	for _, tt := range tests {
		query, err := url.ParseQuery(tt.query)
		if err != nil {
			t.Fatalf("ParseQuery(%q): %v", tt.query, err)
		}

		_, err = parseListParams(query)

		var apiErr *Error

		refused := errors.As(err, &apiErr) && apiErr.Code == errValidationException
		if tt.valid != (err == nil) || tt.valid == refused {
			t.Errorf("parseListParams(%.40q) = %v, want valid %t", tt.query, err, tt.valid)
		}
	}
}

func TestPageByKey_ResumesAfterTheLastKey(t *testing.T) {
	t.Parallel()

	name := func(s string) string { return s }

	first, token, err := pageByKey([]string{"c", "a", "b"}, name, listParams{maxResults: 2}, "list")
	if err != nil || !slices.Equal(first, []string{"a", "b"}) || token == "" {
		t.Fatalf("first page = %v, %q, %v", first, token, err)
	}

	// The last item of the first page is gone and another one has come.
	rest, next, err := pageByKey([]string{"d", "a", "c"}, name, listParams{maxResults: 2, nextToken: token}, "list")
	if err != nil || !slices.Equal(rest, []string{"c", "d"}) || next != "" {
		t.Errorf("second page = %v, %q, %v, want c and d", rest, next, err)
	}

	for _, refused := range []string{token + "!", "bm90LWEtdG9rZW4"} {
		if _, _, err := pageByKey([]string{"a"}, name, listParams{maxResults: 2, nextToken: refused}, "list"); err == nil {
			t.Errorf("token %q was accepted", refused)
		}
	}

	if _, _, err := pageByKey([]string{"a"}, name, listParams{maxResults: 2, nextToken: token}, "another"); err == nil {
		t.Error("the token of another listing was accepted")
	}
}
