package s3

import (
	"bytes"
	"context"
	"fmt"

	"github.com/sivchari/kumo/internal/service"
)

var _ service.Drainer = (*Service)(nil)

// emptyETag is the ETag of no data, which the event of a delete marker carries.
const emptyETag = `"d41d8cd98f00b204e9800998ecf8427e"`

// objectEvent is something that happened to an object, as the destinations of
// its bucket are told of it.
type objectEvent struct {
	// name is the event as a configuration names it, such as
	// eventObjectCreatedPut.
	name      string
	bucket    string
	key       string
	versionID string
	// size and etag describe the object, and are nil and empty in the event of
	// a permanent deletion.
	size *int64
	etag string
}

// emitter sends an event to one kind of destination.
type emitter func(ctx context.Context, event *objectEvent)

// notify sends event to every kind of destination of its bucket, in the
// background where Drain waits for it.
func (s *Service) notify(event *objectEvent) {
	for _, emit := range []emitter{s.emitEventBridge, s.emitSQSNotifications, s.emitLambdaNotifications, s.emitSNSNotifications} {
		s.notifications.Go(func() { emit(context.Background(), event) })
	}
}

// notifyObjectCreated sends the event of the new object obj.
func (s *Service) notifyObjectCreated(bucket, key, name string, obj *Object) {
	size := obj.Size
	s.notify(&objectEvent{name: name, bucket: bucket, key: key, versionID: obj.VersionID, size: &size, etag: obj.ETag})
}

// Deliver stores an object that a service of kumo writes, such as a delivery
// stream, and tells the destinations of the bucket of it as PutObject does.
func (s *Service) Deliver(ctx context.Context, bucket, key string, body []byte) error {
	metadata := map[string]string{"Content-Type": contentTypeBinary}

	obj, err := s.storage.PutObject(ctx, bucket, key, bytes.NewReader(body), metadata)
	if err != nil {
		return fmt.Errorf("failed to deliver s3://%s/%s: %w", bucket, key, err)
	}

	s.notifyObjectCreated(bucket, key, eventObjectCreatedPut, obj)

	return nil
}

// notifyObjectRemoved sends the event of a deletion. versionID is the one the
// request named, if any, and result what Storage returned for it; a deletion
// that found nothing has no event.
func (s *Service) notifyObjectRemoved(bucket, key, versionID string, result *Object) {
	if result == nil || result.LastModified.IsZero() {
		return
	}

	event := &objectEvent{name: eventObjectRemovedDelete, bucket: bucket, key: key, versionID: result.VersionID}

	// A request that names no version and gets a marker back has created it.
	if versionID == "" && result.IsDeleteMarker {
		var empty int64

		event.name, event.size, event.etag = eventObjectRemovedMarker, &empty, emptyETag
	}

	s.notify(event)
}

// Drain waits for the event notifications under way, which write to the
// services they are delivered to.
func (s *Service) Drain(ctx context.Context) error {
	if err := service.WaitContext(ctx, &s.notifications); err != nil {
		return fmt.Errorf("event notifications did not finish: %w", err)
	}

	return nil
}
