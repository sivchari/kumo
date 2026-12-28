package lambda

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sivchari/kumo/internal/httpclient/httpclienttest"
)

// Closing a test server closes the idle connections of http.DefaultTransport,
// which the whole process shares, so this test does not run in parallel.
func TestAsyncDispatcher_ClosingAnotherServerDoesNotRepeatInvoke(t *testing.T) {
	var requests atomic.Int32

	// An InvokeEndpoint that answers 200 without a body.
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		requests.Add(1)
	}))
	t.Cleanup(srv.Close)

	d := newTestDispatcher(t)

	d.deliver(httpclienttest.CloseOnIdle(t), "fn", &asyncEvent{
		deliverer: &endpointDeliverer{client: d.client, endpoint: srv.URL, gate: d.gate("fn")},
		payload:   []byte(`{}`),
		deadline:  time.Now().Add(time.Minute),
	})

	if got := requests.Load(); got != 1 {
		t.Errorf("the function ran %d times, want 1", got)
	}
}
