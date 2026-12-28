//go:build integration

package integration

import (
	"io"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
)

// nullVersionObject is the key "key" of a bucket of its own.
type nullVersionObject struct {
	client *s3.Client
	bucket string
}

func newNullVersionObject(t *testing.T, bucket string) nullVersionObject {
	t.Helper()

	o := nullVersionObject{client: newS3Client(t), bucket: bucket}

	if _, err := o.client.CreateBucket(t.Context(), &s3.CreateBucketInput{Bucket: aws.String(bucket)}); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { cleanupBucketVersions(t, o.client, bucket) })

	return o
}

func (o nullVersionObject) put(t *testing.T, body string) {
	t.Helper()

	if _, err := o.client.PutObject(t.Context(), &s3.PutObjectInput{
		Bucket: aws.String(o.bucket), Key: aws.String("key"), Body: strings.NewReader(body),
	}); err != nil {
		t.Fatal(err)
	}
}

func (o nullVersionObject) delete(t *testing.T, versionID *string) *s3.DeleteObjectOutput {
	t.Helper()

	out, err := o.client.DeleteObject(t.Context(), &s3.DeleteObjectInput{
		Bucket: aws.String(o.bucket), Key: aws.String("key"), VersionId: versionID,
	})
	if err != nil {
		t.Fatal(err)
	}

	return out
}

// read returns the body of the version, or of the current object if nil.
func (o nullVersionObject) read(t *testing.T, versionID *string) string {
	t.Helper()

	out, err := o.client.GetObject(t.Context(), &s3.GetObjectInput{
		Bucket: aws.String(o.bucket), Key: aws.String("key"), VersionId: versionID,
	})
	if err != nil {
		t.Fatalf("GetObject(version %q): %v", aws.ToString(versionID), err)
	}

	defer out.Body.Close()

	body, err := io.ReadAll(out.Body)
	if err != nil {
		t.Fatal(err)
	}

	return string(body)
}

// An object stored before versioning was enabled stays readable as the null
// version after it is overwritten.
func TestS3_Versioning_KeepsTheObjectStoredBefore(t *testing.T) {
	o := newNullVersionObject(t, "test-null-version-kept")
	o.put(t, "before")
	setVersioning(t, o.client, o.bucket, types.BucketVersioningStatusEnabled)
	o.put(t, "after")

	if got := o.read(t, aws.String("null")); got != "before" {
		t.Errorf("null version = %q, want %q", got, "before")
	}
}

// A delete on a suspended bucket replaces the null version with a delete marker
// and leaves the numbered versions.
func TestS3_Versioning_SuspendedDeleteLeavesANullMarker(t *testing.T) {
	o := newNullVersionObject(t, "test-null-version-marker")
	setVersioning(t, o.client, o.bucket, types.BucketVersioningStatusEnabled)
	o.put(t, "numbered")
	setVersioning(t, o.client, o.bucket, types.BucketVersioningStatusSuspended)
	o.put(t, "null")

	if out := o.delete(t, nil); !aws.ToBool(out.DeleteMarker) || aws.ToString(out.VersionId) != "null" {
		t.Errorf("DeleteObject = marker %v, version %q", aws.ToBool(out.DeleteMarker), aws.ToString(out.VersionId))
	}

	listed, err := o.client.ListObjectVersions(t.Context(), &s3.ListObjectVersionsInput{Bucket: aws.String(o.bucket)})
	if err != nil {
		t.Fatal(err)
	}

	if len(listed.Versions) != 1 || len(listed.DeleteMarkers) != 1 ||
		aws.ToString(listed.DeleteMarkers[0].VersionId) != "null" || !aws.ToBool(listed.DeleteMarkers[0].IsLatest) {
		t.Errorf("versions = %d, delete markers = %+v", len(listed.Versions), listed.DeleteMarkers)
	}

	o.delete(t, aws.String("null"))

	if got := o.read(t, nil); got != "numbered" {
		t.Errorf("current after removing the marker = %q, want %q", got, "numbered")
	}
}

// In a bucket that never had versioning, deleting the null version deletes the
// object.
func TestS3_Versioning_DeleteNullVersionWithoutVersioning(t *testing.T) {
	o := newNullVersionObject(t, "test-null-version-unversioned")
	o.put(t, "only")
	o.delete(t, aws.String("null"))

	listed, err := o.client.ListObjectsV2(t.Context(), &s3.ListObjectsV2Input{Bucket: aws.String(o.bucket)})
	if err != nil {
		t.Fatal(err)
	}

	if len(listed.Contents) != 0 {
		t.Errorf("listed %d objects after deleting the null version", len(listed.Contents))
	}
}
