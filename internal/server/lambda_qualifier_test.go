package server

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// SNS and S3 deliver through lambdaAsyncInvoker.
func TestLambdaAsyncInvoker_PassesTheQualifierOn(t *testing.T) {
	t.Parallel()

	const arn = "arn:aws:lambda:us-east-1:000000000000:function:f"

	paths := make(chan string, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths <- r.URL.Path

		w.WriteHeader(http.StatusAccepted)
	}))
	t.Cleanup(srv.Close)

	inv := &lambdaAsyncInvoker{baseURL: srv.URL, httpClient: srv.Client()}

	for target, want := range map[string]string{
		arn:            "/2015-03-31/functions/f/invocations",
		arn + ":ghost": "/2015-03-31/functions/f:ghost/invocations",
	} {
		if err := inv.InvokeAsync(t.Context(), target, []byte(`{}`)); err != nil {
			t.Fatalf("InvokeAsync(%s): %v", target, err)
		}

		if got := <-paths; got != want {
			t.Errorf("InvokeAsync(%s) requested %s, want %s", target, got, want)
		}
	}
}
