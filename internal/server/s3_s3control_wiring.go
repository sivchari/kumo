package server

import (
	"context"
	"fmt"

	"github.com/sivchari/kumo/internal/service"
	"github.com/sivchari/kumo/internal/service/s3"
	"github.com/sivchari/kumo/internal/service/s3control"
)

// bucketTagStoreSetter is satisfied by s3control.Service. A local interface
// keeps this file to the one method the wiring needs.
type bucketTagStoreSetter interface {
	SetBucketTagStore(store s3control.BucketTagStore)
}

// wireS3ControlToS3 lets S3 Control tag a bucket by its ARN on the tag set
// that the S3 bucket tagging API uses, so a tag written through one API is
// visible through the other.
func wireS3ControlToS3(registry *service.Registry) {
	s3ControlSvc, ok := registry.Get("s3control")
	if !ok {
		return
	}

	s3Svc, ok := registry.Get("s3")
	if !ok {
		return
	}

	setter, ok := s3ControlSvc.(bucketTagStoreSetter)
	if !ok {
		return
	}

	s3Typed, ok := s3Svc.(*s3.Service)
	if !ok {
		return
	}

	setter.SetBucketTagStore(&s3BucketTagStore{storage: s3Typed.Storage()})
}

// s3BucketTagStore adapts the S3 storage layer to the s3control.BucketTagStore
// interface.
type s3BucketTagStore struct {
	storage s3.Storage
}

// GetBucketTags returns the tags of bucket.
func (a *s3BucketTagStore) GetBucketTags(ctx context.Context, bucket string) (map[string]string, error) {
	tags, err := a.storage.GetBucketTagging(ctx, bucket)
	if err != nil {
		return nil, translateBucketError(err)
	}

	return tags, nil
}

// UpdateBucketTags atomically rewrites the tags of bucket.
func (a *s3BucketTagStore) UpdateBucketTags(ctx context.Context, bucket string, update func(current map[string]string) (map[string]string, error)) error {
	if err := a.storage.UpdateBucketTagging(ctx, bucket, update); err != nil {
		return translateBucketError(err)
	}

	return nil
}

// translateBucketError maps the S3 NoSuchBucket error to the S3 Control
// sentinel and passes every other error through.
func translateBucketError(err error) error {
	if s3.IsNoSuchBucket(err) {
		return fmt.Errorf("%w: %w", s3control.ErrBucketNotFound, err)
	}

	return err
}
