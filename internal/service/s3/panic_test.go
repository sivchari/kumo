package s3

import "testing"

// brokenStorage panics on every call.
type brokenStorage struct{ Storage }

// Each emitter runs in a goroutine of its own, so a panic it lets through ends
// the process, here the test binary.
func TestEmitNotifications_PanicIsRecovered(t *testing.T) {
	t.Parallel()

	svc := New(brokenStorage{})
	svc.SetSQSPublisher(destinations{})
	svc.SetSNSPublisher(destinations{})
	svc.SetLambdaInvoker(destinations{})

	ctx := t.Context()

	event := &objectEvent{name: eventObjectCreatedPut, bucket: "bucket", key: "key"}

	svc.emitSQSNotifications(ctx, event)
	svc.emitSNSNotifications(ctx, event)
	svc.emitLambdaNotifications(ctx, event)
	svc.emitEventBridge(ctx, event)
}
