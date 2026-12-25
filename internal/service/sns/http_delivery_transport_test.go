package sns

import (
	"cmp"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"sync/atomic"
	"testing"
	"time"
)

// closeOnIdleTransport closes another httptest server at the worst moment for
// its first request: when the connection has become idle and the response has
// not reached the caller yet.
type closeOnIdleTransport struct {
	base   http.RoundTripper
	used   atomic.Bool
	closed atomic.Bool // the other server was closed in that window
}

func (c *closeOnIdleTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if c.used.Swap(true) {
		return c.forward(req)
	}

	returned := make(chan struct{})
	defer close(returned)

	var conn net.Conn

	trace := &httptrace.ClientTrace{
		GotConn: func(info httptrace.GotConnInfo) { conn = info.Conn },
		// The transport calls this before it hands over the response.
		PutIdleConn: func(error) {
			httptest.NewServer(http.NotFoundHandler()).Close()
			c.closed.Store(true)

			// Only a closed connection refuses a deadline. Holding the
			// response back then lets the round trip see the closing first.
			if conn.SetDeadline(time.Time{}) != nil {
				<-returned
			}
		},
	}

	return c.forward(req.WithContext(httptrace.WithClientTrace(req.Context(), trace)))
}

func (c *closeOnIdleTransport) forward(req *http.Request) (*http.Response, error) {
	resp, err := c.base.RoundTrip(req)
	if err != nil {
		return nil, fmt.Errorf("round trip: %w", err)
	}

	return resp, nil
}

// Every httptest.Server.Close closes the idle connections of
// http.DefaultTransport. That must not fail a POST the endpoint has answered,
// or the retry delivers the message a second time.
func TestHTTPDeliverer_ClosingAnotherServerDoesNotRepeatDelivery(t *testing.T) {
	t.Parallel()

	var posts atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		posts.Add(1)
	}))
	t.Cleanup(srv.Close)

	d := newHTTPDeliverer()
	d.retryDelay = time.Millisecond
	transport := &closeOnIdleTransport{base: cmp.Or(d.client.Transport, http.DefaultTransport)}
	d.client = &http.Client{Timeout: httpTestTimeout, Transport: transport}

	d.send(httpRequest{url: srv.URL, header: http.Header{}})

	if !transport.closed.Load() {
		t.Fatal("the other server was not closed during the delivery")
	}

	if got := posts.Load(); got != 1 {
		t.Errorf("endpoint received %d posts, want 1", got)
	}
}
