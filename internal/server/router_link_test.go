package server

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestRouter_LinkActionBeatsListBuckets guards the GET / collision: a link
// such as an SNS SubscribeURL is answered by its service, while any other GET
// / still reaches the S3-style route.
func TestRouter_LinkActionBeatsListBuckets(t *testing.T) {
	t.Parallel()

	r := NewRouter(slog.New(slog.NewTextHandler(io.Discard, nil)))

	var called string

	mark := func(name string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			called = name

			w.WriteHeader(http.StatusOK)
		}
	}

	r.Handle(http.MethodGet, "/", mark("list-buckets"))
	r.AddLinkActionHandler("ConfirmSubscription", mark("link"))

	tests := []struct {
		name   string
		method string
		target string
		want   string
	}{
		{"link", http.MethodGet, "/?Action=ConfirmSubscription&TopicArn=t&Token=k", "link"},
		{"other action", http.MethodGet, "/?Action=Other", "list-buckets"},
		{"no action", http.MethodGet, "/", "list-buckets"},
	}

	for _, tt := range tests {
		called = ""

		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), tt.method, tt.target, http.NoBody))

		if called != tt.want {
			t.Errorf("%s: handled by %q, want %q", tt.name, called, tt.want)
		}
	}
}
