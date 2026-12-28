package lambda

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/sivchari/kumo/internal/httpclient"
)

// flakyEndpoint is an InvokeEndpoint whose first requests fail.
type flakyEndpoint struct {
	url      string
	failures int32
	count    atomic.Int32
	requests chan struct{}
}

func newFlakyEndpoint(t *testing.T, failures int32) *flakyEndpoint {
	t.Helper()

	e := &flakyEndpoint{failures: failures, requests: make(chan struct{}, 8)}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if e.count.Add(1) <= e.failures {
			w.WriteHeader(http.StatusInternalServerError)
		}

		e.requests <- struct{}{}
	}))
	t.Cleanup(srv.Close)
	e.url = srv.URL

	return e
}

func (e *flakyEndpoint) await(t *testing.T, requests int) {
	t.Helper()

	for range requests {
		select {
		case <-e.requests:
		case <-time.After(5 * time.Second):
			t.Fatalf("requests = %d, want more", e.count.Load())
		}
	}
}

// The service of kumo lives as long as the process: a testing/synctest bubble
// that invokes a function has to end, and what it leaves in the dispatcher has
// to work outside of it.
//
// Not parallel: the switch of the connections is that of the whole process.
func TestInvoke_OutlivesABubble(t *testing.T) {
	t.Cleanup(httpclient.UseConnectionsOnce())

	// The invocation type of an asynchronous invocation.
	const event = "Event"

	tests := []struct {
		name string
		// invocationType is that of the invocation made inside the bubble and,
		// after it, of the one made outside.
		inside, outside string
		// failures is the number of requests the endpoint fails first, which an
		// asynchronous invocation retries.
		failures int32
		requests int
	}{
		{name: "synchronous", requests: 2},
		{name: "asynchronous", inside: event, outside: event, requests: 2},
		{name: "asynchronous, then synchronous", inside: event, requests: 2},
		{name: "retried", inside: event, outside: event, failures: 2, requests: 4},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			endpoint := newFlakyEndpoint(t, tt.failures)
			svc := newInvokeTestService(t, "fn", endpoint.url)
			invoke := func(t *testing.T, invocationType string) {
				t.Helper()

				rec := httptest.NewRecorder()
				svc.Invoke(rec, invokeRequest(t, "fn", invocationType))

				if rec.Code >= http.StatusMultipleChoices {
					t.Errorf("status = %d; body = %s", rec.Code, rec.Body)
				}
			}

			synctest.Test(t, func(t *testing.T) {
				invoke(t, tt.inside)

				// Lets the retries be made: the clock of a bubble stops when its
				// function returns.
				time.Sleep(time.Minute)
			})

			invoke(t, tt.outside)
			endpoint.await(t, tt.requests)
		})
	}
}
