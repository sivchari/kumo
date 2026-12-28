package s3

import (
	"context"
	"net/http"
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

	_, svc := newNotificationTestService(t, bucket)
	serve(t, svc.PutBucketNotificationConfiguration, http.MethodPut, bucket, "", "notification",
		`<NotificationConfiguration>`+lambdaConfigXML("fn", []string{eventObjectCreatedAll}, "")+`</NotificationConfiguration>`, nil)

	invoker := heldLambdaInvoker{release: make(chan struct{}), invoked: make(chan struct{}, 1)}
	svc.SetLambdaInvoker(invoker)

	serve(t, svc.PutObject, http.MethodPut, bucket, "hello.txt", "", "hello", nil)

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
