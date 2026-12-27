package secretsmanager

import (
	"net/http"
	"testing"
)

// pathRecorder accepts every request and keeps its path.
type pathRecorder struct{ path string }

func (p *pathRecorder) RoundTrip(req *http.Request) (*http.Response, error) {
	p.path = req.URL.Path

	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: http.NoBody}, nil
}

func TestHTTPLambdaInvoker_PassesTheQualifierOn(t *testing.T) {
	t.Parallel()

	recorder := &pathRecorder{}
	inv := &httpLambdaInvoker{client: &http.Client{Transport: recorder}}

	err := inv.Invoke(t.Context(), "arn:aws:lambda:us-east-1:000000000000:function:rotate:ghost", []byte(`{}`))
	if err != nil {
		t.Fatalf("Invoke: %v", err)
	}

	if want := "/2015-03-31/functions/rotate:ghost/invocations"; recorder.path != want {
		t.Errorf("requested %s, want %s", recorder.path, want)
	}
}
