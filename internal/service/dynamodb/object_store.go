package dynamodb

import (
	"context"
	"errors"
)

// ErrNoSuchBucket is returned by an ObjectStore when the bucket does not exist.
var ErrNoSuchBucket = errors.New("dynamodb: no such bucket")

// ObjectStore is the S3 access that table exports and imports need.
//
// The server wires it to kumo's own S3 service, so no request leaves the
// process. Without a store, exports and imports fail as if S3 were
// unreachable.
type ObjectStore interface {
	// BucketExists reports whether the bucket exists.
	BucketExists(ctx context.Context, bucket string) (bool, error)
	// PutObject stores body under key and returns the object's ETag without quotes.
	PutObject(ctx context.Context, bucket, key, contentType string, body []byte) (string, error)
	// ListKeys returns every key under prefix in ascending order. It returns
	// ErrNoSuchBucket when the bucket does not exist.
	ListKeys(ctx context.Context, bucket, prefix string) ([]string, error)
	// GetObject returns the body stored under key. It returns ErrNoSuchBucket
	// when the bucket does not exist.
	GetObject(ctx context.Context, bucket, key string) ([]byte, error)
}

// objectStoreSetter is implemented by storages that accept an ObjectStore.
type objectStoreSetter interface {
	SetObjectStore(store ObjectStore)
}

// SetObjectStore installs the S3 access used by ExportTableToPointInTime and
// ImportTable. It is a no-op when the storage does not support exports.
func (s *Service) SetObjectStore(store ObjectStore) {
	if setter, ok := s.storage.(objectStoreSetter); ok {
		setter.SetObjectStore(store)
	}
}

// SetObjectStore installs the S3 access used by ExportTableToPointInTime and
// ImportTable.
func (m *MemoryStorage) SetObjectStore(store ObjectStore) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.objectStore = store
}
