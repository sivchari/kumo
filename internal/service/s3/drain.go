package s3

import (
	"context"
	"fmt"

	"github.com/sivchari/kumo/internal/service"
)

var _ service.Drainer = (*Service)(nil)

// emitter sends the event of a new object to one kind of destination.
type emitter func(ctx context.Context, bucket, key, eventName string, size int64, etag string)

// notifyObjectCreated sends the event of obj to EventBridge and through
// emitters, in the background where Drain waits for it.
func (s *Service) notifyObjectCreated(bucket, key, eventName string, obj *Object, emitters ...emitter) {
	s.notifications.Go(func() { s.emitObjectCreatedEvent(context.Background(), bucket, key, obj.Size, obj.ETag) })

	for _, emit := range emitters {
		s.notifications.Go(func() { emit(context.Background(), bucket, key, eventName, obj.Size, obj.ETag) })
	}
}

// Drain waits for the event notifications under way, which write to the
// services they are delivered to.
//
// Notifications to EventBridge and Lambda go through kumo's own HTTP listener,
// so they cannot arrive once the server has closed it.
func (s *Service) Drain(ctx context.Context) error {
	if err := service.WaitContext(ctx, &s.notifications); err != nil {
		return fmt.Errorf("event notifications did not finish: %w", err)
	}

	return nil
}
