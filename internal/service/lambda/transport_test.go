package lambda

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sivchari/kumo/internal/httpclient/httpclienttest"
)

// newSilentEndpoint starts an InvokeEndpoint that answers 200 without a body
// and counts the requests.
func newSilentEndpoint(t *testing.T) (string, *atomic.Int32) {
	t.Helper()

	var requests atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		requests.Add(1)
	}))
	t.Cleanup(srv.Close)

	return srv.URL, &requests
}

func TestAsyncDispatcher_ClosingAnotherServerDoesNotRepeatInvoke(t *testing.T) {
	t.Parallel()

	endpoint, requests := newSilentEndpoint(t)
	d := newTestDispatcher(t)

	d.deliver(httpclienttest.CloseOnIdle(t), "fn", &asyncEvent{
		deliverer: &endpointDeliverer{client: d.client, endpoint: endpoint, gate: d.gate("fn")},
		payload:   []byte(`{}`),
		deadline:  time.Now().Add(time.Minute),
	})

	if got := requests.Load(); got != 1 {
		t.Errorf("the function ran %d times, want 1", got)
	}
}

func TestInvoke_ClosingAnotherServerDoesNotFailInvoke(t *testing.T) {
	t.Parallel()

	endpoint, _ := newSilentEndpoint(t)
	svc := newInvokeTestService(t, "fn", endpoint)

	rec := httptest.NewRecorder()
	svc.Invoke(rec, invokeRequest(t, "fn", "").WithContext(httpclienttest.CloseOnIdle(t)))

	if rec.Code != http.StatusOK {
		t.Errorf("status = %d, want 200; body = %s", rec.Code, rec.Body)
	}
}
