// Package httpclient configures the HTTP clients kumo sends requests with.
package httpclient

import "net/http"

// NewTransport returns a transport that is set up like http.DefaultTransport
// but has a connection pool of its own.
//
// Anyone in the process may close the idle connections of
// http.DefaultTransport, as every httptest.Server.Close does. A request whose
// response has no body can then fail although the server has answered it, and
// a retry sends it a second time.
//
// Each transport keeps its own connections, so create one per long-lived
// client, and one per request only with keep-alives disabled, as
// NewSwitchableTransport does.
func NewTransport() *http.Transport {
	if base, ok := http.DefaultTransport.(*http.Transport); ok {
		return base.Clone()
	}

	// Without ForceAttemptHTTP2, a clone offers HTTP/2 without speaking it.
	return &http.Transport{Proxy: http.ProxyFromEnvironment, ForceAttemptHTTP2: true}
}
