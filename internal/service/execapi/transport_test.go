package execapi

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/sivchari/kumo/internal/httpclient/httpclienttest"
)

func TestForwardHTTP_ClosingAnotherServerDoesNotFailRequest(t *testing.T) {
	t.Parallel()

	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(backend.Close)

	rec := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(httpclienttest.CloseOnIdle(t), http.MethodGet, "/", http.NoBody)

	forwardHTTP(rec, req, backend.URL)

	if rec.Code != http.StatusNoContent {
		t.Errorf("status = %d, want 204", rec.Code)
	}
}
