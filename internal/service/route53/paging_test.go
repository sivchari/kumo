package route53

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// A marker is the ID the next page starts at, so the listing takes the form of
// every ID a zone can have, those of older data directories included.
func TestListHostedZones_MarkerForms(t *testing.T) {
	t.Parallel()

	svc := New(NewMemoryStorage())

	tests := map[string]int{
		"Z1PA6795UKMFR9": http.StatusOK,
		legacyID:         http.StatusOK,
		"garbage":        http.StatusBadRequest,
		"Z1%2F":          http.StatusBadRequest,
	}

	for marker, want := range tests {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/2013-04-01/hostedzone?marker="+marker, http.NoBody)
		rec := httptest.NewRecorder()
		svc.ListHostedZones(rec, req)

		if rec.Code != want {
			t.Errorf("marker=%q: got status %d, want %d: %s", marker, rec.Code, want, rec.Body)
		}
	}
}
