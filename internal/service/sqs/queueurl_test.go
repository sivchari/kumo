package sqs

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"testing"
)

// A server embedded behind TLS has to hand out https queue URLs; the
// integration tests reach kumo over plain HTTP only.
func TestRequestQueueURL_TLS(t *testing.T) {
	t.Parallel()

	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", http.NoBody)
	r.Host = "kumo.example.com:4566"
	r.TLS = &tls.ConnectionState{}

	got := requestQueueURL(r, "http://localhost:4566/000000000000/test-queue")
	if want := "https://kumo.example.com:4566/000000000000/test-queue"; got != want {
		t.Errorf("requestQueueURL() = %q, want %q", got, want)
	}
}
