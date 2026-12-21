package server

import (
	"bytes"
	"context"
	"fmt"
	"math"
	"strings"

	"github.com/sivchari/kumo/internal/service"
	"github.com/sivchari/kumo/internal/service/dynamodb"
	"github.com/sivchari/kumo/internal/service/s3"
)

// wireDynamoDBToS3 gives DynamoDB table exports and imports access to the
// objects of the S3 service, in process, so ExportTableToPointInTime writes
// into and ImportTable reads from the same buckets the S3 API serves.
//
// Without this wiring every export and import fails, because the DynamoDB
// service has no object store to talk to.
func wireDynamoDBToS3(registry *service.Registry) {
	dynamoSvc, ok := registry.Get("dynamodb")
	if !ok {
		return
	}

	s3Svc, ok := registry.Get("s3")
	if !ok {
		return
	}

	dynamoTyped, ok := dynamoSvc.(*dynamodb.Service)
	if !ok {
		return
	}

	s3Typed, ok := s3Svc.(*s3.Service)
	if !ok {
		return
	}

	dynamoTyped.SetObjectStore(&dynamoDBObjectStore{storage: s3Typed.Storage()})
}

// dynamoDBObjectStore adapts the S3 storage layer to the dynamodb.ObjectStore
// interface.
type dynamoDBObjectStore struct {
	storage s3.Storage
}

// BucketExists reports whether the S3 bucket exists.
func (a *dynamoDBObjectStore) BucketExists(ctx context.Context, bucket string) (bool, error) {
	exists, err := a.storage.BucketExists(ctx, bucket)
	if err != nil {
		return false, fmt.Errorf("failed to look up bucket %s: %w", bucket, err)
	}

	return exists, nil
}

// PutObject stores body in the bucket and returns the ETag S3 assigned.
func (a *dynamoDBObjectStore) PutObject(ctx context.Context, bucket, key, contentType string, body []byte) (string, error) {
	obj, err := a.storage.PutObject(ctx, bucket, key, bytes.NewReader(body), map[string]string{"Content-Type": contentType})
	if err != nil {
		return "", translateDynamoDBObjectError(err)
	}

	return strings.Trim(obj.ETag, `"`), nil
}

// ListKeys returns every key under prefix.
func (a *dynamoDBObjectStore) ListKeys(ctx context.Context, bucket, prefix string) ([]string, error) {
	objects, _, err := a.storage.ListObjects(ctx, bucket, prefix, "", math.MaxInt)
	if err != nil {
		return nil, translateDynamoDBObjectError(err)
	}

	keys := make([]string, 0, len(objects))
	for i := range objects {
		keys = append(keys, objects[i].Key)
	}

	return keys, nil
}

// GetObject returns the body of an object.
func (a *dynamoDBObjectStore) GetObject(ctx context.Context, bucket, key string) ([]byte, error) {
	obj, err := a.storage.GetObject(ctx, bucket, key)
	if err != nil {
		return nil, translateDynamoDBObjectError(err)
	}

	return obj.Body, nil
}

// translateDynamoDBObjectError maps the S3 NoSuchBucket error to the DynamoDB
// sentinel and wraps every other error.
func translateDynamoDBObjectError(err error) error {
	if s3.IsNoSuchBucket(err) {
		return fmt.Errorf("%w: %w", dynamodb.ErrNoSuchBucket, err)
	}

	return fmt.Errorf("s3 request failed: %w", err)
}
