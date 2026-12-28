package s3

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestParseByteRange(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		header     string
		size       int64
		start, end int64
		ok         bool
	}{
		{"bytes=100-199", 1000, 100, 199, true},
		{"bytes=900-9999", 1000, 900, 999, true}, // clamped to the object
		{"bytes=-100", 1000, 900, 999, true},     // the last bytes
		{"bytes=500-", 1000, 500, 999, true},
		{"bytes=1000-", 1000, 0, 0, false},        // starts past the end
		{"bytes=200-100", 1000, 0, 0, false},      // inverted
		{"bytes=0-99,200-299", 1000, 0, 0, false}, // several ranges
		{"items=0-99", 1000, 0, 0, false},         // another unit
		{"bytes=-1", 0, 0, 0, false},              // nothing to take from
	} {
		start, end, ok := parseByteRange(tc.header, tc.size)
		if ok != tc.ok || (ok && (start != tc.start || end != tc.end)) {
			t.Errorf("parseByteRange(%q, %d) = %d, %d, %v, want %d, %d, %v",
				tc.header, tc.size, start, end, ok, tc.start, tc.end, tc.ok)
		}
	}
}

// A range GetObject cannot serve is 416, and a header of another unit is
// ignored.
func TestGetObject_Range(t *testing.T) {
	t.Parallel()

	const body = "0123456789abcdef"

	store, svc := newNotificationTestService(t, "range")
	if _, err := store.PutObject(t.Context(), "range", "blob", strings.NewReader(body), nil); err != nil {
		t.Fatalf("PutObject: %v", err)
	}

	for _, tc := range []struct {
		header       string
		status       int
		body         string
		contentRange string
	}{
		{"bytes=2-5", http.StatusPartialContent, "2345", "bytes 2-5/16"},
		{"bytes=99-", http.StatusRequestedRangeNotSatisfiable, "", "bytes */16"},
		{"items=0-3", http.StatusOK, body, ""},
	} {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody)
		req.SetPathValue("bucket", "range")
		req.SetPathValue("key", "blob")
		req.Header.Set("Range", tc.header)

		w := httptest.NewRecorder()
		svc.GetObject(w, req)

		if w.Code != tc.status || w.Header().Get("Content-Range") != tc.contentRange ||
			(tc.body != "" && w.Body.String() != tc.body) {
			t.Errorf("Range %q = %d, Content-Range %q, body %q", tc.header, w.Code, w.Header().Get("Content-Range"), w.Body.String())
		}
	}
}
