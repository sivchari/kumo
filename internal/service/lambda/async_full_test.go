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
	endpoint := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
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

	// One event is under way at most, on top of those the queue holds.
	var err error
	for range asyncQueueCapacity + 2 {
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
