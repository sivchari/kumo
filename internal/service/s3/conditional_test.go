package s3

import (
	"net/http"
	"testing"
	"time"
)

const (
	testETag           = `"abc123"`
	ifMatchHeader      = "If-Match"
	ifNoneMatchHeader  = "If-None-Match"
	ifModifiedHeader   = "If-Modified-Since"
	ifUnmodifiedHeader = "If-Unmodified-Since"
)

var testModified = time.Date(2024, 1, 1, 12, 0, 0, 0, time.UTC)

// GET and HEAD evaluate their preconditions in the order of RFC 9110 §13.2.2.
func TestEvalGetObjectPreconditions(t *testing.T) {
	t.Parallel()

	earlier := testModified.Add(-time.Hour).Format(timeFormatHTTP)
	later := testModified.Add(time.Hour).Format(timeFormatHTTP)

	for name, tc := range map[string]struct {
		header map[string]string
		want   preconditionResult
	}{
		"none":                      {nil, preconditionPass},
		"match, unquoted":           {map[string]string{ifMatchHeader: "abc123"}, preconditionPass},
		"match fails":               {map[string]string{ifMatchHeader: `"other"`}, preconditionFailed},
		"none-match hits":           {map[string]string{ifNoneMatchHeader: testETag}, preconditionNotModified},
		"none-match in a list":      {map[string]string{ifNoneMatchHeader: `"other", ` + testETag}, preconditionNotModified},
		"modified since":            {map[string]string{ifModifiedHeader: earlier}, preconditionPass},
		"not modified since":        {map[string]string{ifModifiedHeader: later}, preconditionNotModified},
		"unmodified since fails":    {map[string]string{ifUnmodifiedHeader: earlier}, preconditionFailed},
		"match beats unmodified":    {map[string]string{ifMatchHeader: testETag, ifUnmodifiedHeader: earlier}, preconditionPass},
		"none-match beats modified": {map[string]string{ifNoneMatchHeader: testETag, ifModifiedHeader: earlier}, preconditionNotModified},
	} {
		header := http.Header{}
		for key, value := range tc.header {
			header.Set(key, value)
		}

		if got := evalGetObjectPreconditions(header, testETag, testModified); got != tc.want {
			t.Errorf("%s: got %d, want %d", name, got, tc.want)
		}
	}
}

func TestEvalCopySourcePreconditions(t *testing.T) {
	t.Parallel()

	earlier := testModified.Add(-time.Hour).Format(timeFormatHTTP)

	for name, tc := range map[string]struct {
		header, value string
		want          bool
	}{
		"match":          {"X-Amz-Copy-Source-If-Match", testETag, true},
		"match fails":    {"X-Amz-Copy-Source-If-Match", `"other"`, false},
		"none-match":     {"X-Amz-Copy-Source-If-None-Match", testETag, false},
		"modified since": {"X-Amz-Copy-Source-If-Unmodified-Since", earlier, false},
	} {
		header := http.Header{}
		header.Set(tc.header, tc.value)

		if got := evalCopySourcePreconditions(header, testETag, testModified); got != tc.want {
			t.Errorf("%s: got %v, want %v", name, got, tc.want)
		}
	}
}
