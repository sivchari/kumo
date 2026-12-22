package server

import (
	"bytes"
	"context"
	"fmt"

	"github.com/sivchari/kumo/internal/service"
	"github.com/sivchari/kumo/internal/service/acmpca"
	"github.com/sivchari/kumo/internal/service/s3"
)

// wireACMPCAToS3 gives AWS Private CA audit reports access to the buckets of
// the S3 service, in process, so CreateCertificateAuthorityAuditReport writes
// the report into the same bucket the S3 API serves.
//
// Without this wiring every audit report fails, because the AWS Private CA
// service has no object store to write to.
func wireACMPCAToS3(registry *service.Registry) {
	pcaSvc, ok := registry.Get("acmpca")
	if !ok {
		return
	}

	s3Svc, ok := registry.Get("s3")
	if !ok {
		return
	}

	pcaTyped, ok := pcaSvc.(*acmpca.Service)
	if !ok {
		return
	}

	s3Typed, ok := s3Svc.(*s3.Service)
	if !ok {
		return
	}

	pcaTyped.SetObjectStore(&acmpcaObjectStore{storage: s3Typed.Storage()})
}

// acmpcaObjectStore adapts the S3 storage layer to the acmpca.ObjectStore
// interface.
type acmpcaObjectStore struct {
	storage s3.Storage
}

// BucketExists reports whether the S3 bucket exists.
func (a *acmpcaObjectStore) BucketExists(ctx context.Context, bucket string) (bool, error) {
	exists, err := a.storage.BucketExists(ctx, bucket)
	if err != nil {
		return false, fmt.Errorf("failed to look up bucket %s: %w", bucket, err)
	}

	return exists, nil
}

// PutObject stores body in the bucket.
func (a *acmpcaObjectStore) PutObject(ctx context.Context, bucket, key, contentType string, body []byte) error {
	if _, err := a.storage.PutObject(ctx, bucket, key, bytes.NewReader(body), map[string]string{"Content-Type": contentType}); err != nil {
		return fmt.Errorf("s3 request failed: %w", err)
	}

	return nil
}
