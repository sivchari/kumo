//go:build integration

package integration

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
)

// A bucket name outside the naming rules is refused.
func TestS3_CreateBucket_Names(t *testing.T) {
	for _, name := range []string{
		"ab", strings.Repeat("a", 64), "Upper-case", "under_score", "-leading", "trailing.", "two..dots",
		"192.168.5.4", "xn--name", "sthree-name", "amzn-s3-demo-name", "name-s3alias", "name--ol-s3",
		"name.mrap", "name--x-s3", "name--table-s3",
	} {
		if status, code := sendS3(t, http.MethodPut, "/"+name, ""); status != http.StatusBadRequest || code != "InvalidBucketName" {
			t.Errorf("CreateBucket(%q) = %d %q, want 400 InvalidBucketName", name, status, code)
		}
	}

	client := newS3Client(t)

	for _, name := range []string{"a.b", "1-name.with.dots", strings.Repeat("b", 63)} {
		if _, err := client.CreateBucket(t.Context(), &s3.CreateBucketInput{Bucket: aws.String(name)}); err != nil {
			t.Errorf("CreateBucket(%q): %v", name, err)

			continue
		}

		t.Cleanup(func() {
			_, _ = client.DeleteBucket(context.Background(), &s3.DeleteBucketInput{Bucket: aws.String(name)})
		})
	}
}

// Creating an owned bucket again succeeds in us-east-1 and conflicts elsewhere,
// and each bucket reports the location it was created with.
func TestS3_CreateBucket_AgainAndLocation(t *testing.T) {
	client := newRequestBucket(t, "test-again-default")
	regional := &s3.CreateBucketInput{
		Bucket:                    aws.String("test-again-regional"),
		CreateBucketConfiguration: &types.CreateBucketConfiguration{LocationConstraint: types.BucketLocationConstraintEuWest1},
	}

	if _, err := client.CreateBucket(t.Context(), regional); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteBucket(context.Background(), &s3.DeleteBucketInput{Bucket: regional.Bucket})
	})

	if _, err := client.CreateBucket(t.Context(), &s3.CreateBucketInput{Bucket: aws.String("test-again-default")}); err != nil {
		t.Errorf("creating a us-east-1 bucket again: %v", err)
	}

	_, err := client.CreateBucket(t.Context(), regional)
	assertS3Error(t, err, "BucketAlreadyOwnedByYou", http.StatusConflict)

	for bucket, want := range map[string]types.BucketLocationConstraint{"test-again-default": "", "test-again-regional": "eu-west-1"} {
		out, err := client.GetBucketLocation(t.Context(), &s3.GetBucketLocationInput{Bucket: aws.String(bucket)})
		if err != nil || out.LocationConstraint != want {
			t.Errorf("GetBucketLocation(%s) = %+v, %v, want %q", bucket, out, err, want)
		}
	}

	_, err = client.GetBucketLocation(t.Context(), &s3.GetBucketLocationInput{Bucket: aws.String("test-again-missing")})
	assertS3Error(t, err, "NoSuchBucket", http.StatusNotFound)
}

// Listings repeat their delimiter and, asked for encoding-type=url, encode the
// key names in them.
func TestS3_Listing_EncodingType(t *testing.T) {
	client := newRequestBucket(t, "test-listing-encoding")
	bucket := aws.String("test-listing-encoding")

	for _, key := range []string{"a b+c(1).txt", "dir one/file"} {
		if _, err := client.PutObject(t.Context(), &s3.PutObjectInput{Bucket: bucket, Key: aws.String(key), Body: strings.NewReader("x")}); err != nil {
			t.Fatal(err)
		}
	}

	v2, err := client.ListObjectsV2(t.Context(), &s3.ListObjectsV2Input{Bucket: bucket, Delimiter: aws.String("/"), EncodingType: types.EncodingTypeUrl})
	if err != nil {
		t.Fatal(err)
	}

	if got := aws.ToString(v2.Delimiter); got != "/" || v2.EncodingType != types.EncodingTypeUrl {
		t.Errorf("ListObjectsV2 Delimiter = %q, EncodingType = %q", got, v2.EncodingType)
	}

	const wantKey, wantPrefix = "a+b%2Bc%281%29.txt", "dir+one/"

	if len(v2.Contents) != 1 || aws.ToString(v2.Contents[0].Key) != wantKey ||
		len(v2.CommonPrefixes) != 1 || aws.ToString(v2.CommonPrefixes[0].Prefix) != wantPrefix {
		t.Errorf("ListObjectsV2 = %+v %+v, want %q and %q", v2.Contents, v2.CommonPrefixes, wantKey, wantPrefix)
	}

	v1, err := client.ListObjects(t.Context(), &s3.ListObjectsInput{Bucket: bucket, EncodingType: types.EncodingTypeUrl})
	if err != nil || len(v1.Contents) != 2 || aws.ToString(v1.Contents[0].Key) != wantKey {
		t.Errorf("ListObjects = %+v, %v, want %q first", v1, err, wantKey)
	}

	versions, err := client.ListObjectVersions(t.Context(), &s3.ListObjectVersionsInput{Bucket: bucket, Delimiter: aws.String("/"), EncodingType: types.EncodingTypeUrl})
	if err != nil || aws.ToString(versions.Delimiter) != "/" || len(versions.Versions) != 1 || aws.ToString(versions.Versions[0].Key) != wantKey {
		t.Errorf("ListObjectVersions = %+v, %v", versions, err)
	}

	if _, err := client.CreateMultipartUpload(t.Context(), &s3.CreateMultipartUploadInput{Bucket: bucket, Key: aws.String("up load")}); err != nil {
		t.Fatal(err)
	}

	uploads, err := client.ListMultipartUploads(t.Context(), &s3.ListMultipartUploadsInput{Bucket: bucket, EncodingType: types.EncodingTypeUrl})
	if err != nil || len(uploads.Uploads) != 1 || aws.ToString(uploads.Uploads[0].Key) != "up+load" {
		t.Errorf("ListMultipartUploads = %+v, %v", uploads, err)
	}

	if status, code := sendS3(t, http.MethodGet, "/test-listing-encoding?list-type=2&encoding-type=base64", ""); status != http.StatusBadRequest || code != "InvalidArgument" {
		t.Errorf("encoding-type=base64 = %d %q, want 400 InvalidArgument", status, code)
	}

	for _, key := range []string{"a b+c(1).txt", "dir one/file"} {
		_, _ = client.DeleteObject(context.Background(), &s3.DeleteObjectInput{Bucket: bucket, Key: aws.String(key)})
	}
}

// The Location of a completed upload is the URL of the object.
func TestS3_CompleteMultipartUpload_Location(t *testing.T) {
	client := newRequestBucket(t, "test-complete-location")
	bucket, key := aws.String("test-complete-location"), aws.String("dir/a b")

	upload, err := client.CreateMultipartUpload(t.Context(), &s3.CreateMultipartUploadInput{Bucket: bucket, Key: key})
	if err != nil {
		t.Fatal(err)
	}

	part, err := client.UploadPart(t.Context(), &s3.UploadPartInput{
		Bucket: bucket, Key: key, UploadId: upload.UploadId, PartNumber: aws.Int32(1), Body: strings.NewReader("data"),
	})
	if err != nil {
		t.Fatal(err)
	}

	out, err := client.CompleteMultipartUpload(t.Context(), &s3.CompleteMultipartUploadInput{
		Bucket: bucket, Key: key, UploadId: upload.UploadId,
		MultipartUpload: &types.CompletedMultipartUpload{Parts: []types.CompletedPart{{PartNumber: aws.Int32(1), ETag: part.ETag}}},
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteObject(context.Background(), &s3.DeleteObjectInput{Bucket: bucket, Key: key})
	})

	want := testEndpoint() + "/test-complete-location/dir/a%20b"
	if got := aws.ToString(out.Location); got != want {
		t.Errorf("Location = %q, want %q", got, want)
	}
}

// DeleteObjects names a delete marker it wrote apart from the version it
// deleted, and refuses a missing bucket as a whole.
func TestS3_DeleteObjects_Results(t *testing.T) {
	client := newRequestBucket(t, "test-delete-results")
	bucket, key := aws.String("test-delete-results"), aws.String("key")

	_, err := client.PutBucketVersioning(t.Context(), &s3.PutBucketVersioningInput{
		Bucket: bucket, VersioningConfiguration: &types.VersioningConfiguration{Status: types.BucketVersioningStatusEnabled},
	})
	if err != nil {
		t.Fatal(err)
	}

	put, err := client.PutObject(t.Context(), &s3.PutObjectInput{Bucket: bucket, Key: key, Body: strings.NewReader("x")})
	if err != nil {
		t.Fatal(err)
	}

	deleteOne := func(version *string) types.DeletedObject {
		out, err := client.DeleteObjects(t.Context(), &s3.DeleteObjectsInput{
			Bucket: bucket, Delete: &types.Delete{Objects: []types.ObjectIdentifier{{Key: key, VersionId: version}}},
		})
		if err != nil || len(out.Deleted) != 1 {
			t.Fatalf("DeleteObjects = %+v, %v", out, err)
		}

		return out.Deleted[0]
	}

	marker := deleteOne(nil)
	if marker.VersionId != nil || !aws.ToBool(marker.DeleteMarker) || marker.DeleteMarkerVersionId == nil {
		t.Errorf("deleting the key: VersionId = %q, DeleteMarker = %v, DeleteMarkerVersionId = %q",
			aws.ToString(marker.VersionId), aws.ToBool(marker.DeleteMarker), aws.ToString(marker.DeleteMarkerVersionId))
	}

	removed := deleteOne(marker.DeleteMarkerVersionId)
	if aws.ToString(removed.VersionId) != aws.ToString(marker.DeleteMarkerVersionId) || !aws.ToBool(removed.DeleteMarker) {
		t.Errorf("deleting the marker: %q, %v", aws.ToString(removed.VersionId), aws.ToBool(removed.DeleteMarker))
	}

	version := deleteOne(put.VersionId)
	if aws.ToString(version.VersionId) != aws.ToString(put.VersionId) || version.DeleteMarker != nil {
		t.Errorf("deleting the version: %q, %v", aws.ToString(version.VersionId), aws.ToBool(version.DeleteMarker))
	}

	_, err = client.DeleteObjects(t.Context(), &s3.DeleteObjectsInput{
		Bucket: aws.String("test-delete-missing"), Delete: &types.Delete{Objects: []types.ObjectIdentifier{{Key: key}}},
	})
	assertS3Error(t, err, "NoSuchBucket", http.StatusNotFound)
}
