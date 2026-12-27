package amp

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sivchari/kumo/internal/httpclient/httpclienttest"
)

func TestRemoteWrite_ClosingAnotherServerDoesNotFailWrite(t *testing.T) {
	t.Parallel()

	// Prometheus answers a remote write with an empty 204.
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(backend.Close)

	store := NewMemoryStorage()

	ws, err := store.CreateWorkspace(t.Context(), "proxy", nil)
	if err != nil {
		t.Fatal(err)
	}

	svc := New(store, strings.TrimPrefix(backend.URL, "http://"))

	req := httptest.NewRequestWithContext(httpclienttest.CloseOnIdle(t), http.MethodPost,
		"/workspaces/"+ws.WorkspaceID+"/api/v1/remote_write", strings.NewReader("sample"))
	req.SetPathValue("workspaceId", ws.WorkspaceID)

	rec := httptest.NewRecorder()
	svc.RemoteWrite(rec, req)

	if rec.Code != http.StatusNoContent {
		t.Errorf("status = %d, want 204", rec.Code)
	}
}
