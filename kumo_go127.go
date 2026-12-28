//go:build go1.27

package kumo

import (
	"net/http/httptest"
	"testing"

	"github.com/sivchari/kumo/internal/httpclient"
)

// NewTestServer creates a new in-process AWS emulator server that uses the
// httptest in-memory network instead of a loopback listener, which makes it
// usable from within a testing/synctest bubble. It requires Go 1.27 or later.
//
// The server is shut down automatically when the test ends. Requests must be
// sent with the client returned by httptest.Server.Client, since the server is
// not reachable over the loopback network. That client routes every request to
// the server regardless of the destination address, so the base endpoint can be
// any URL:
//
//	srv := kumo.NewTestServer(t)
//	client := s3.NewFromConfig(cfg, func(o *s3.Options) {
//	    o.BaseEndpoint = aws.String("http://example.com")
//	    o.HTTPClient = srv.Client()
//	})
//
// From the first call on, kumo uses a connection to an HTTP endpoint of its own
// for one request only, in the whole process.
func NewTestServer(t testing.TB) *httptest.Server {
	t.Helper()
	// A kept connection would keep a bubble from ending. Never restored, since
	// servers of other tests may still be in use.
	httpclient.UseConnectionsOnce()

	return httptest.NewTestServer(t, handler())
}
