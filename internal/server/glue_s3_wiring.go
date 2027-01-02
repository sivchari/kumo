package server

import (
	"bytes"
	"context"
	"fmt"

	"github.com/sivchari/kumo/internal/service"
	"github.com/sivchari/kumo/internal/service/glue"
	"github.com/sivchari/kumo/internal/service/s3"
)

// wireGlueToS3 lets Glue write the metadata of the Iceberg tables it creates
// into the buckets the S3 API serves.
func wireGlueToS3(registry *service.Registry) {
	glueSvc, ok := registry.Get("glue")
	if !ok {
		return
	}

	s3Svc, ok := registry.Get("s3")
	if !ok {
		return
	}

	glueTyped, ok := glueSvc.(*glue.Service)
	if !ok {
		return
	}

	s3Typed, ok := s3Svc.(*s3.Service)
	if !ok {
		return
	}

	glueTyped.SetObjectStore(&glueObjectStore{storage: s3Typed.Storage()})
}

// glueObjectStore adapts the S3 storage layer to the glue.ObjectStore
// interface.
type glueObjectStore struct {
	storage s3.Storage
}

// PutObject stores body in the bucket.
func (a *glueObjectStore) PutObject(ctx context.Context, bucket, key string, body []byte) error {
	if _, err := a.storage.PutObject(ctx, bucket, key, bytes.NewReader(body), nil); err != nil {
		return fmt.Errorf("failed to put object %s/%s: %w", bucket, key, err)
	}

	return nil
}
