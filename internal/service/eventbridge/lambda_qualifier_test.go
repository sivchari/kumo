package eventbridge

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDeliverToLambda_PassesTheQualifierOn(t *testing.T) {
	t.Parallel()

	paths := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths <- r.URL.Path

		w.WriteHeader(http.StatusAccepted)
	}))
	t.Cleanup(server.Close)

	s := NewMemoryStorage(WithBaseURL(server.URL))
	target := &Target{ID: "t", Arn: "arn:aws:lambda:us-east-1:000000000000:function:f:ghost"}

	if err := s.deliverToLambda(target, []byte(`{}`)); err != nil {
		t.Fatalf("deliverToLambda: %v", err)
	}

	if got, want := <-paths, "/2015-03-31/functions/f:ghost/invocations"; got != want {
		t.Errorf("requested %s, want %s", got, want)
	}
}
