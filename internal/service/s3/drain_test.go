package s3

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// heldLambdaInvoker holds every InvokeAsync until release is closed and then
// counts it.
type heldLambdaInvoker struct {
	release chan struct{}
	invoked chan struct{}
}

func (i heldLambdaInvoker) InvokeAsync(context.Context, string, []byte) error {
	<-i.release

	i.invoked <- struct{}{}

	return nil
}

func TestDrain_WaitsForNotifications(t *testing.T) {
	t.Parallel()

	const bucket = "drain-notify"

	_, svc := newLambdaNotificationTestService(t, bucket)
	putLambdaNotificationConfig(t, svc, bucket, []string{eventObjectCreatedAll})

	invoker := heldLambdaInvoker{release: make(chan struct{}), invoked: make(chan struct{}, 1)}
	svc.SetLambdaInvoker(invoker)

	w := httptest.NewRecorder()
	svc.PutObject(w, putObjectRequest(t, bucket, "hello.txt", "hello"))

	if w.Code != http.StatusOK {
		t.Fatalf("PutObject status: got %d (body=%s)", w.Code, w.Body.String())
	}

	ended, cancel := context.WithCancel(t.Context())
	cancel()

	if err := svc.Drain(ended); err == nil {
		t.Error("Drain with a notification under way succeeded")
	}

	close(invoker.release)

	if err := svc.Drain(t.Context()); err != nil {
		t.Fatalf("Drain: %v", err)
	}

	if len(invoker.invoked) != 1 {
		t.Error("Drain returned before the notification was delivered")
	}
}
