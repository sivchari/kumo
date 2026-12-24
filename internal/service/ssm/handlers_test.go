package ssm

import (
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The SDK cannot send a MaxResults beyond int32, so the integration tests
// cannot reach the values whose page end overflows int.
func TestListings_HugeMaxResultsWithNextToken(t *testing.T) {
	t.Parallel()

	storage := NewMemoryStorage()
	s := New(storage)

	for _, name := range []string{"/huge/a", "/huge/b"} {
		if _, err := storage.PutParameter(t.Context(), &PutParameterRequest{Name: name, Value: "v"}); err != nil {
			t.Fatal(err)
		}
	}

	tests := map[string]struct {
		handler http.HandlerFunc
		members string
	}{
		"DescribeParameters":  {handler: s.DescribeParameters},
		"GetParametersByPath": {handler: s.GetParametersByPath, members: `"Path":"/huge",`},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			body := fmt.Sprintf(`{%s"MaxResults":%d,"NextToken":"/huge/b"}`, tt.members, math.MaxInt)
			rec := httptest.NewRecorder()
			tt.handler(rec, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(body)))

			if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"/huge/b"`) {
				t.Errorf("got status %d and body %s, want the parameter the token names", rec.Code, rec.Body)
			}
		})
	}
}
