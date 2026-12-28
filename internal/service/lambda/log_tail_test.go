package lambda

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A function run by an InvokeEndpoint has the log tail of one run by a Runtime
// API handler.
func TestInvoke_LogTailOfAnEndpoint(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	t.Cleanup(srv.Close)

	svc := newInvokeTestService(t, "fn", srv.URL)
	req := invokeRequest(t, "fn", "")
	req.Header.Set(headerLogType, logTypeTail)

	rec := httptest.NewRecorder()
	svc.Invoke(rec, req)

	tail, err := base64.StdEncoding.DecodeString(rec.Header().Get(headerLogResult))
	if err != nil {
		t.Fatalf("log tail is not base64: %v", err)
	}

	want := "START RequestId: " + rec.Header().Get(headerRequestID) + " Version: $LATEST\n"
	if !strings.HasPrefix(string(tail), want) {
		t.Errorf("log tail = %q, want it to start with %q", tail, want)
	}
}
