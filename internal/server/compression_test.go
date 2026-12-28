package server

import (
	"bytes"
	"compress/gzip"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A compressed body that is broken or grows past the bound is refused in the
// shape of the protocol, before the service sees it. What the dispatchers accept
// is tested against a running server.
func TestDispatchers_RefusedCompressedBody(t *testing.T) {
	t.Parallel()

	var oversized bytes.Buffer

	writer := gzip.NewWriter(&oversized)
	if _, err := writer.Write(make([]byte, maxDecompressedRequestBytes+1)); err != nil {
		t.Fatalf("failed to compress: %v", err)
	}

	if err := writer.Close(); err != nil {
		t.Fatalf("failed to compress: %v", err)
	}

	reached := func() { t.Error("the service was reached") }

	jsonDispatcher := NewJSONProtocolDispatcher()
	jsonDispatcher.Register("Test", func(http.ResponseWriter, *http.Request) { reached() })

	queryDispatcher := NewQueryProtocolDispatcher()
	queryDispatcher.RegisterAction("Do", "Test", "test", func(http.ResponseWriter, *http.Request) { reached() })

	cborDispatcher := NewCBORProtocolDispatcher()
	cborDispatcher.Register("Test", func(http.ResponseWriter, *http.Request, string) { reached() })

	tests := []struct {
		name        string
		dispatcher  http.Handler
		path        string
		body        string
		status      int
		code        string
		contentType string
	}{
		{name: "JSON broken", dispatcher: jsonDispatcher, path: "/", body: "not gzip", status: http.StatusBadRequest, code: "SerializationException", contentType: "application/x-amz-json-1.0"},
		{name: "Query too large", dispatcher: queryDispatcher, path: "/", body: oversized.String(), status: http.StatusRequestEntityTooLarge, code: "RequestEntityTooLargeException", contentType: "text/xml; charset=utf-8"},
		{name: "CBOR broken", dispatcher: cborDispatcher, path: "/service/Test/operation/Do", body: "not gzip", status: http.StatusBadRequest, code: "SerializationException", contentType: "application/cbor"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, tt.path, strings.NewReader(tt.body))
			r.Header.Set(headerContentEncoding, encodingGzip)
			// The JSON dispatcher routes by this header; the others do not read it.
			r.Header.Set("X-Amz-Target", "Test.Do")

			w := httptest.NewRecorder()
			tt.dispatcher.ServeHTTP(w, r)

			if w.Code != tt.status || w.Header().Get("Content-Type") != tt.contentType || !strings.Contains(w.Body.String(), tt.code) {
				t.Errorf("status %d, Content-Type %q, body %q; want %d, %q and the code %s",
					w.Code, w.Header().Get("Content-Type"), w.Body.String(), tt.status, tt.contentType, tt.code)
			}
		})
	}
}
