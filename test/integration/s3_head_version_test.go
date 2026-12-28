//go:build integration

package integration

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/sivchari/golden"
)

// refusalOf reports the status of a refused read and whether the response says
// it met a delete marker. A HEAD response has no body to take an error code
// from.
func refusalOf(t *testing.T, err error) map[string]any {
	t.Helper()

	var respErr *awshttp.ResponseError
	if !errors.As(err, &respErr) {
		t.Fatalf("error = %v, want a response error", err)
	}

	return map[string]any{
		"status":       respErr.HTTPStatusCode(),
		"deleteMarker": respErr.Response.Header.Get("X-Amz-Delete-Marker"),
	}
}

func TestS3_HeadObject_Versions(t *testing.T) {
	client := newS3Client(t)
	ctx := t.Context()
	bucket := "test-head-versions"
	key := aws.String("key")
	g := golden.New(t, golden.WithIgnoreFields("ResultMetadata", "LastModified"))

	if _, err := client.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: aws.String(bucket)}); err != nil {
		t.Fatalf("failed to create bucket: %v", err)
	}

	var versions []*string

	t.Cleanup(func() {
		for _, version := range versions {
			_, _ = client.DeleteObject(context.Background(), &s3.DeleteObjectInput{Bucket: aws.String(bucket), Key: key, VersionId: version})
		}

		_, _ = client.DeleteBucket(context.Background(), &s3.DeleteBucketInput{Bucket: aws.String(bucket)})
	})

	put := func(cacheControl string) *string {
		t.Helper()

		// S3 reports no storage class for an object in STANDARD.
		out, err := client.PutObject(ctx, &s3.PutObjectInput{
			Bucket: aws.String(bucket), Key: key, Body: strings.NewReader(cacheControl), CacheControl: aws.String(cacheControl),
			StorageClass: types.StorageClassStandard,
		})
		if err != nil {
			t.Fatalf("failed to put object: %v", err)
		}

		return out.VersionId
	}

	head := func(name string, version *string) {
		t.Helper()

		out, err := client.HeadObject(ctx, &s3.HeadObjectInput{Bucket: aws.String(bucket), Key: key, VersionId: version})
		if err != nil {
			t.Fatalf("failed to head %s: %v", name, err)
		}

		g.Assert(t.Name()+"_"+name, out)
	}

	// An object stored before versioning is the null version of its key.
	put("max-age=1")
	head("unversioned_null", aws.String("null"))

	_, err := client.PutBucketVersioning(ctx, &s3.PutBucketVersioningInput{
		Bucket:                  aws.String(bucket),
		VersioningConfiguration: &types.VersioningConfiguration{Status: types.BucketVersioningStatusEnabled},
	})
	if err != nil {
		t.Fatalf("failed to enable versioning: %v", err)
	}

	older := put("max-age=2")
	newer := put("max-age=3")
	versions = append(versions, older, newer)

	head("older", older)

	deleted, err := client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: aws.String(bucket), Key: key})
	if err != nil {
		t.Fatalf("failed to delete object: %v", err)
	}

	versions = append(versions, deleted.VersionId)

	_, err = client.HeadObject(ctx, &s3.HeadObjectInput{Bucket: aws.String(bucket), Key: key})
	g.Assert(t.Name()+"_deleted", refusalOf(t, err))

	_, err = client.HeadObject(ctx, &s3.HeadObjectInput{Bucket: aws.String(bucket), Key: key, VersionId: deleted.VersionId})
	g.Assert(t.Name()+"_delete_marker", refusalOf(t, err))

	_, err = client.GetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(bucket), Key: key, VersionId: deleted.VersionId})
	g.Assert(t.Name()+"_get_delete_marker", refusalOf(t, err))
}
