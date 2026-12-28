package lambda

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestInvoke_EventRefusedWhenQueueIsFull(t *testing.T) {
	t.Parallel()

	release := make(chan struct{})
	arrived := make(chan struct{}, 1)
	endpoint := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		select {
		case arrived <- struct{}{}:
		default:
		}

		<-release
	}))
	svc := New(NewMemoryStorage("http://lambda.test"), "http://lambda.test")

	t.Cleanup(func() {
		if err := svc.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}

		close(release)
		endpoint.Close()
	})

	if _, err := svc.storage.CreateFunction(t.Context(), &CreateFunctionRequest{
		FunctionName:   "busy",
		Role:           testRoleARN,
		InvokeEndpoint: endpoint.URL,
	}); err != nil {
		t.Fatalf("CreateFunction: %v", err)
	}

	// The first event is with the endpoint before the queue is filled, so that
	// none leaves the queue once it is full.
	if err := svc.InvokeAsync(t.Context(), "busy", []byte(`{}`)); err != nil {
		t.Fatalf("InvokeAsync: %v", err)
	}

	<-arrived

	var err error
	for range asyncQueueCapacity + 1 {
		if err = svc.InvokeAsync(t.Context(), "busy", []byte(`{}`)); err != nil {
			break
		}
	}

	if !errors.Is(err, ErrAsyncQueueFull) {
		t.Fatalf("InvokeAsync = %v, want %v", err, ErrAsyncQueueFull)
	}

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/2015-03-31/functions/busy/invocations", strings.NewReader(`{}`))
	req.Header.Set("X-Amz-Invocation-Type", invocationEvent)

	rec := httptest.NewRecorder()
	svc.Invoke(rec, req)

	if rec.Code != http.StatusTooManyRequests || !strings.Contains(rec.Body.String(), ErrTooManyRequests) {
		t.Errorf("Invoke = %d %s, want 429 %s", rec.Code, rec.Body, ErrTooManyRequests)
	}
}
