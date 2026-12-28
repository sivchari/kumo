package httpclient

import (
	"errors"
	"net/http"
	"sync/atomic"
)

// connectionsUsedOnce is the switch UseConnectionsOnce turns.
var connectionsUsedOnce atomic.Bool

// UseConnectionsOnce makes the transports of NewSwitchableTransport use each
// connection for one request only, until restore is called.
//
// It is for a process that uses kumo inside testing/synctest bubbles: a
// connection kept from a request made inside a bubble keeps that bubble from
// ending, and closing or reusing it from outside of the bubble is fatal.
func UseConnectionsOnce() (restore func()) {
	before := connectionsUsedOnce.Swap(true)

	return func() { connectionsUsedOnce.Store(before) }
}

// switchableTransport is the transport NewSwitchableTransport returns.
type switchableTransport struct {
	pooled *http.Transport
}

// NewSwitchableTransport returns a transport that sends like pooled, which keeps
// connections from one request to the next, unless UseConnectionsOnce is in
// effect. The caller must not change pooled afterwards.
func NewSwitchableTransport(pooled *http.Transport) http.RoundTripper {
	return &switchableTransport{pooled: pooled}
}

// RoundTrip sends req, on a connection of its own while connections are used
// once.
func (t *switchableTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	transport := t.pooled

	if connectionsUsedOnce.Load() {
		// A transport of its own, so that no request touches the connection of
		// another. Disabling keep-alives also closes the HTTP/2 connection of a
		// canceled request, which would otherwise stay idle for a while.
		transport = t.pooled.Clone()
		transport.DisableKeepAlives = true
	}

	resp, err := transport.RoundTrip(req)
	if err != nil {
		return nil, roundTripError{err}
	}

	return resp, nil
}

// CloseIdleConnections closes the idle connections kept.
func (t *switchableTransport) CloseIdleConnections() {
	t.pooled.CloseIdleConnections()
}

// roundTripError is an error of the transport underneath, which reads the same
// and still tells whether it is a timeout: a url.Error asks the error it wraps
// itself, not its chain.
type roundTripError struct{ err error }

func (e roundTripError) Error() string { return e.err.Error() }

func (e roundTripError) Unwrap() error { return e.err }

// Timeout reports whether the request failed because it took too long.
func (e roundTripError) Timeout() bool {
	var timeout interface{ Timeout() bool }

	return errors.As(e.err, &timeout) && timeout.Timeout()
}
