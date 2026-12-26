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
func TestListings_MaxResultsBeyondInt32(t *testing.T) {
	t.Parallel()

	s := New(NewMemoryStorage())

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

			body := fmt.Sprintf(`{%s"MaxResults":%d}`, tt.members, math.MaxInt)
			rec := httptest.NewRecorder()
			tt.handler(rec, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(body)))

			if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), ErrInvalidParameterValue) {
				t.Errorf("got status %d and body %s, want %s", rec.Code, rec.Body, ErrInvalidParameterValue)
			}
		})
	}
}
