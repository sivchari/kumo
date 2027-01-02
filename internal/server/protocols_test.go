package server

import (
	"net/http"
	"testing"
)

// A client gets the protocol that it speaks from the first byte of a plain
// connection.
func TestNewHTTPServer_Protocols(t *testing.T) {
	t.Parallel()

	http1 := new(http.Protocols)
	http1.SetHTTP1(true)

	h2c := new(http.Protocols)
	h2c.SetUnencryptedHTTP2(true)

	tests := []struct {
		name      string
		protocols *http.Protocols
		want      string
	}{
		{name: "HTTP/1.1", protocols: http1, want: "HTTP/1.1"},
		{name: "HTTP/2 without TLS", protocols: h2c, want: "HTTP/2.0"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ln := serve(t, newStoppingServer(), http.NotFoundHandler())

			transport := &http.Transport{DialContext: ln.dial, Protocols: tt.protocols}
			t.Cleanup(transport.CloseIdleConnections)

			req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://kumo.test/", http.NoBody)
			if err != nil {
				t.Fatalf("NewRequestWithContext() error = %v", err)
			}

			resp, err := (&http.Client{Transport: transport}).Do(req)
			if err != nil {
				t.Fatalf("Do() error = %v", err)
			}

			defer func() { _ = resp.Body.Close() }()

			if resp.Proto != tt.want {
				t.Errorf("request served as %q, want %q", resp.Proto, tt.want)
			}
		})
	}
}
