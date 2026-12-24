package s3

import "testing"

// brokenStorage panics on every call.
type brokenStorage struct{ Storage }

// Each emitter runs in a goroutine of its own, so a panic it lets through ends
// the process, here the test binary.
func TestEmitNotifications_PanicIsRecovered(t *testing.T) {
	t.Parallel()

	svc := New(brokenStorage{}, "")
	svc.SetSQSPublisher(&fakeSQSPublisher{})
	svc.SetSNSPublisher(newFakeSNSPublisher())
	svc.SetLambdaInvoker(&fakeLambdaInvoker{})

	ctx := t.Context()

	svc.emitSQSNotifications(ctx, "bucket", "key", eventObjectCreatedPut, 1, "etag")
	svc.emitSNSNotifications(ctx, "bucket", "key", eventObjectCreatedPut, 1, "etag")
	svc.emitLambdaNotifications(ctx, "bucket", "key", eventObjectCreatedPut, 1, "etag")
	svc.emitObjectCreatedEvent(ctx, "bucket", "key", 1, "etag")
}
