// Package httpclienttest reproduces, for tests, what another part of the
// process can do to a request of an HTTP client.
package httpclienttest

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"sync/atomic"
	"testing"
	"time"
)

// CloseOnIdle returns a context under which another httptest server is closed
// at the worst moment for the first request made with it: when its connection
// has become idle and the response has not reached the caller yet. The test
// fails if that moment never comes.
//
// A request on http.DefaultTransport then fails although the server has
// answered it; one on a transport of its own does not. The responses must have
// no body: a connection with one becomes idle only after the caller has read
// it, and the caller would block here.
func CloseOnIdle(t *testing.T) context.Context {
	t.Helper()

	var (
		conn   atomic.Value
		closed atomic.Bool
	)

	done := make(chan struct{})

	t.Cleanup(func() {
		close(done)

		if !closed.Load() {
			t.Error("no connection became idle, so no server was closed during the request")
		}
	})

	return httptrace.WithClientTrace(t.Context(), &httptrace.ClientTrace{
		GotConn: func(info httptrace.GotConnInfo) { conn.CompareAndSwap(nil, info.Conn) },
		// The transport calls this before it hands over the response.
		PutIdleConn: func(error) {
			if !closed.CompareAndSwap(false, true) {
				return
			}

			httptest.NewServer(http.NotFoundHandler()).Close()

			// Only a closed connection refuses a deadline. Holding the
			// response back then lets the round trip see the closing first.
			if c, ok := conn.Load().(net.Conn); ok && c.SetDeadline(time.Time{}) != nil {
				<-done
			}
		},
	})
}
