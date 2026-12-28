//go:build integration

package integration

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/sivchari/golden"
)

func newS3Client(t *testing.T) *s3.Client {
	t.Helper()

	return s3.NewFromConfig(awsConfig(t), func(o *s3.Options) {
		o.BaseEndpoint = aws.String(testEndpoint())
		o.UsePathStyle = true
	})
}

// assertS3Error requires err to be the S3 error of the given code and status.
func assertS3Error(t *testing.T, err error, code string, status int) {
	t.Helper()

	assertS3ErrorCode(t, err, code)

	var response *awshttp.ResponseError
	if errors.As(err, &response) && response.HTTPStatusCode() != status {
		t.Errorf("%s status = %d, want %d", code, response.HTTPStatusCode(), status)
	}
}

// Requests for what does not exist fail, and so does deleting a bucket that
// still holds an object.
func TestS3_MissingAndNonEmpty(t *testing.T) {
	client := newS3Client(t)
	ctx := t.Context()
	bucket := aws.String("test-missing-and-non-empty")
	missing := aws.String("test-missing-bucket")
	key := aws.String("kept")

	if _, err := client.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: bucket}); err != nil {
		t.Fatalf("failed to create bucket: %v", err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteObject(context.Background(), &s3.DeleteObjectInput{Bucket: bucket, Key: key})
		_, _ = client.DeleteBucket(context.Background(), &s3.DeleteBucketInput{Bucket: bucket})
	})

	_, err := client.PutObject(ctx, &s3.PutObjectInput{Bucket: missing, Key: key, Body: strings.NewReader("x")})
	assertS3Error(t, err, "NoSuchBucket", http.StatusNotFound)

	_, err = client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: missing, Key: key})
	assertS3Error(t, err, "NoSuchBucket", http.StatusNotFound)

	_, err = client.GetObject(ctx, &s3.GetObjectInput{Bucket: bucket, Key: key})
	assertS3Error(t, err, "NoSuchKey", http.StatusNotFound)

	if _, err := client.PutObject(ctx, &s3.PutObjectInput{Bucket: bucket, Key: key, Body: strings.NewReader("x")}); err != nil {
		t.Fatalf("PutObject: %v", err)
	}

	head, err := client.HeadObject(ctx, &s3.HeadObjectInput{Bucket: bucket, Key: key})
	if err != nil || aws.ToString(head.ContentType) != "application/octet-stream" {
		t.Errorf("ContentType without one stored = %v (err %v)", head, err)
	}

	_, err = client.GetObject(ctx, &s3.GetObjectInput{Bucket: bucket, Key: key, VersionId: aws.String("v999")})
	assertS3Error(t, err, "NoSuchVersion", http.StatusNotFound)

	_, err = client.DeleteBucket(ctx, &s3.DeleteBucketInput{Bucket: bucket})
	assertS3Error(t, err, "BucketNotEmpty", http.StatusConflict)

	if _, err := client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: bucket, Key: key}); err != nil {
		t.Fatalf("DeleteObject: %v", err)
	}

	if _, err := client.DeleteBucket(ctx, &s3.DeleteBucketInput{Bucket: bucket}); err != nil {
		t.Fatalf("DeleteBucket: %v", err)
	}

	if _, err := client.HeadBucket(ctx, &s3.HeadBucketInput{Bucket: bucket}); err == nil {
		t.Error("the deleted bucket is still there")
	}
}

func TestS3_ListObjects(t *testing.T) {
	client := newS3Client(t)
	ctx := t.Context()
	bucketName := "test-list-objects"

	// Create bucket
	_, err := client.CreateBucket(ctx, &s3.CreateBucketInput{
		Bucket: aws.String(bucketName),
	})
	if err != nil {
		t.Fatalf("failed to create bucket: %v", err)
	}

	t.Cleanup(func() {
		// Clean up objects
		for _, key := range []string{"file1.txt", "file2.txt", "dir/file3.txt"} {
			_, _ = client.DeleteObject(context.Background(), &s3.DeleteObjectInput{
				Bucket: aws.String(bucketName),
				Key:    aws.String(key),
			})
		}
		_, _ = client.DeleteBucket(context.Background(), &s3.DeleteBucketInput{
			Bucket: aws.String(bucketName),
		})
	})

	// Put multiple objects
	keys := []string{"file1.txt", "file2.txt", "dir/file3.txt"}
	for _, key := range keys {
		_, err = client.PutObject(ctx, &s3.PutObjectInput{
			Bucket: aws.String(bucketName),
			Key:    aws.String(key),
			Body:   bytes.NewReader([]byte("content")),
		})
		if err != nil {
			t.Fatalf("failed to put object %s: %v", key, err)
		}
	}

	// List all objects
	result, err := client.ListObjectsV2(ctx, &s3.ListObjectsV2Input{
		Bucket: aws.String(bucketName),
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ETag", "LastModified", "ResultMetadata")).Assert(t.Name()+"_all", result)

	// List with prefix
	result, err = client.ListObjectsV2(ctx, &s3.ListObjectsV2Input{
		Bucket: aws.String(bucketName),
		Prefix: aws.String("dir/"),
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ETag", "LastModified", "ResultMetadata")).Assert(t.Name()+"_prefix", result)

	// Common prefixes count towards KeyCount, and StartAfter skips keys.
	result, err = client.ListObjectsV2(ctx, &s3.ListObjectsV2Input{
		Bucket:     aws.String(bucketName),
		Delimiter:  aws.String("/"),
		StartAfter: aws.String("a"),
	})
	if err != nil {
		t.Fatal(err)
	}
	// The Delimiter echo is left to the day kumo sends it.
	golden.New(t, golden.WithIgnoreFields("Delimiter", "ETag", "LastModified", "ResultMetadata")).Assert(t.Name()+"_delimiter", result)

	result, err = client.ListObjectsV2(ctx, &s3.ListObjectsV2Input{
		Bucket:     aws.String(bucketName),
		StartAfter: aws.String("file1.txt"),
	})
	if err != nil || len(result.Contents) != 1 || aws.ToString(result.Contents[0].Key) != "file2.txt" {
		t.Errorf("ListObjectsV2 after file1.txt = %v (err %v), want file2.txt", result, err)
	}

	// ListObjects names the next marker when a delimiter is set.
	old, err := client.ListObjects(ctx, &s3.ListObjectsInput{Bucket: aws.String(bucketName), Delimiter: aws.String("/"), MaxKeys: aws.Int32(1)})
	if err != nil || !aws.ToBool(old.IsTruncated) || aws.ToString(old.NextMarker) != "dir/" {
		t.Errorf("first page of ListObjects = %v (err %v), want NextMarker dir/", old, err)
	}
}

func newS3PresignClient(t *testing.T) *s3.PresignClient {
	t.Helper()

	return s3.NewPresignClient(newS3Client(t))
}

// Presigned PUT and GET URLs address the object the key names when the key
// holds empty, "." or ".." segments, a leading or trailing slash, or
// characters the SDK percent-encodes.
func TestS3_PresignedURL_PutAndGet(t *testing.T) {
	client := newS3Client(t)
	presign := newS3PresignClient(t)
	ctx := t.Context()
	bucket := aws.String("test-presigned-put-get")
	key := aws.String("/dir//./a/../b+c !(1)/")

	if _, err := client.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: bucket}); err != nil {
		t.Fatalf("failed to create bucket: %v", err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteObject(context.Background(), &s3.DeleteObjectInput{Bucket: bucket, Key: key})
		_, _ = client.DeleteBucket(context.Background(), &s3.DeleteBucketInput{Bucket: bucket})
	})

	put, err := presign.PresignPutObject(ctx, &s3.PutObjectInput{Bucket: bucket, Key: key})
	if err != nil {
		t.Fatalf("failed to presign PutObject: %v", err)
	}

	if status, body := doPresigned(t, put.Method, put.URL, "presigned body"); status != http.StatusOK {
		t.Fatalf("presigned PUT = %d %s", status, body)
	}

	get, err := presign.PresignGetObject(ctx, &s3.GetObjectInput{Bucket: bucket, Key: key})
	if err != nil {
		t.Fatalf("failed to presign GetObject: %v", err)
	}

	if status, body := doPresigned(t, get.Method, get.URL, ""); status != http.StatusOK || body != "presigned body" {
		t.Errorf("presigned GET = %d %q", status, body)
	}

	if _, err := client.HeadObject(ctx, &s3.HeadObjectInput{Bucket: bucket, Key: key}); err != nil {
		t.Errorf("the object is not under the key presigned: %v", err)
	}
}

func TestS3_PresignedURL_Expired(t *testing.T) {
	client := newS3Client(t)
	presign := newS3PresignClient(t)
	ctx := t.Context()
	bucket := aws.String("test-presigned-expired")
	key := aws.String("test-expired-key.txt")

	if _, err := client.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: bucket}); err != nil {
		t.Fatalf("failed to create bucket: %v", err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteObject(context.Background(), &s3.DeleteObjectInput{Bucket: bucket, Key: key})
		_, _ = client.DeleteBucket(context.Background(), &s3.DeleteBucketInput{Bucket: bucket})
	})

	expiresSoon := func(opts *s3.PresignOptions) { opts.Expires = time.Second }

	put, err := presign.PresignPutObject(ctx, &s3.PutObjectInput{Bucket: bucket, Key: key}, expiresSoon)
	if err != nil {
		t.Fatalf("failed to presign PutObject: %v", err)
	}

	get, err := presign.PresignGetObject(ctx, &s3.GetObjectInput{Bucket: bucket, Key: key}, expiresSoon)
	if err != nil {
		t.Fatalf("failed to presign GetObject: %v", err)
	}

	if status, body := doPresigned(t, put.Method, put.URL, "in time"); status != http.StatusOK && status != http.StatusForbidden {
		t.Fatalf("presigned PUT = %d %s", status, body)
	}

	// Expiry is monotonic, so poll until the server rejects the URL instead
	// of sleeping past the 1s expiration.
	waitFor(t, 10*time.Second, "presigned URL rejected after expiry", func() bool {
		status, body := doPresigned(t, get.Method, get.URL, "")
		if status != http.StatusOK && status != http.StatusNotFound && status != http.StatusForbidden {
			t.Fatalf("presigned GET = %d %s", status, body)
		}

		return status == http.StatusForbidden
	})

	if status, body := doPresigned(t, put.Method, put.URL, "late"); status != http.StatusForbidden {
		t.Errorf("expired presigned PUT = %d %s, want 403", status, body)
	}
}

func doPresigned(t *testing.T, method, presignedURL, body string) (int, string) {
	t.Helper()

	req, err := http.NewRequestWithContext(t.Context(), method, presignedURL, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, presignedURL, err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}

	return resp.StatusCode, string(respBody)
}

// Multipart Upload Tests

func TestS3_MultipartUpload_BasicFlow(t *testing.T) {
	client := newS3Client(t)
	ctx := t.Context()
	bucketName := "test-multipart-basic"
	key := "large-file.bin"

	// Create bucket
	_, err := client.CreateBucket(ctx, &s3.CreateBucketInput{
		Bucket: aws.String(bucketName),
	})
	if err != nil {
		t.Fatalf("failed to create bucket: %v", err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteObject(context.Background(), &s3.DeleteObjectInput{
			Bucket: aws.String(bucketName),
			Key:    aws.String(key),
		})
		_, _ = client.DeleteBucket(context.Background(), &s3.DeleteBucketInput{
			Bucket: aws.String(bucketName),
		})
	})

	// Create multipart upload
	createResult, err := client.CreateMultipartUpload(ctx, &s3.CreateMultipartUploadInput{
		Bucket: aws.String(bucketName),
		Key:    aws.String(key),
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("UploadId", "ResultMetadata")).Assert(t.Name()+"_create", createResult)

	uploadID := createResult.UploadId

	// Upload parts
	part1Content := strings.Repeat("A", 5*1024*1024) // 5MB minimum part size
	part2Content := strings.Repeat("B", 5*1024*1024)

	part1Result, err := client.UploadPart(ctx, &s3.UploadPartInput{
		Bucket:     aws.String(bucketName),
		Key:        aws.String(key),
		UploadId:   uploadID,
		PartNumber: aws.Int32(1),
		Body:       strings.NewReader(part1Content),
	})
	if err != nil {
		t.Fatalf("failed to upload part 1: %v", err)
	}

	part2Result, err := client.UploadPart(ctx, &s3.UploadPartInput{
		Bucket:     aws.String(bucketName),
		Key:        aws.String(key),
		UploadId:   uploadID,
		PartNumber: aws.Int32(2),
		Body:       strings.NewReader(part2Content),
	})
	if err != nil {
		t.Fatalf("failed to upload part 2: %v", err)
	}

	// Complete multipart upload
	_, err = client.CompleteMultipartUpload(ctx, &s3.CompleteMultipartUploadInput{
		Bucket:   aws.String(bucketName),
		Key:      aws.String(key),
		UploadId: uploadID,
		MultipartUpload: &types.CompletedMultipartUpload{
			Parts: []types.CompletedPart{
				{PartNumber: aws.Int32(1), ETag: part1Result.ETag},
				{PartNumber: aws.Int32(2), ETag: part2Result.ETag},
			},
		},
	})
	if err != nil {
		t.Fatalf("failed to complete multipart upload: %v", err)
	}

	// Verify the object was created
	getResult, err := client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(bucketName),
		Key:    aws.String(key),
	})
	if err != nil {
		t.Fatalf("failed to get object: %v", err)
	}
	defer getResult.Body.Close()

	body, err := io.ReadAll(getResult.Body)
	if err != nil {
		t.Fatalf("failed to read body: %v", err)
	}

	expectedContent := part1Content + part2Content
	if string(body) != expectedContent {
		t.Errorf("content mismatch: expected length %d, got %d", len(expectedContent), len(body))
	}
}

// An upload takes parts numbered 1 to 10000 for its own key, and completes
// with the ETags of its parts in ascending order.
func TestS3_MultipartUpload_Refused(t *testing.T) {
	client := newS3Client(t)
	ctx := t.Context()
	bucket := aws.String("test-multipart-refused")
	key := aws.String("object")

	if _, err := client.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: bucket}); err != nil {
		t.Fatalf("failed to create bucket: %v", err)
	}

	upload, err := client.CreateMultipartUpload(ctx, &s3.CreateMultipartUploadInput{Bucket: bucket, Key: key})
	if err != nil {
		t.Fatalf("CreateMultipartUpload: %v", err)
	}

	t.Cleanup(func() {
		_, _ = client.AbortMultipartUpload(context.Background(), &s3.AbortMultipartUploadInput{Bucket: bucket, Key: key, UploadId: upload.UploadId})
		_, _ = client.DeleteBucket(context.Background(), &s3.DeleteBucketInput{Bucket: bucket})
	})

	uploadPart := func(key *string, number int32) (*s3.UploadPartOutput, error) {
		return client.UploadPart(ctx, &s3.UploadPartInput{
			Bucket: bucket, Key: key, UploadId: upload.UploadId, PartNumber: aws.Int32(number), Body: strings.NewReader("part"),
		})
	}

	_, err = uploadPart(key, 10001)
	assertS3Error(t, err, "InvalidArgument", http.StatusBadRequest)

	_, err = uploadPart(aws.String("another"), 1)
	assertS3Error(t, err, "NoSuchUpload", http.StatusNotFound)

	first, err := uploadPart(key, 1)
	if err != nil {
		t.Fatalf("UploadPart: %v", err)
	}

	second, err := uploadPart(key, 2)
	if err != nil {
		t.Fatalf("UploadPart: %v", err)
	}

	part := func(number int32, etag *string) types.CompletedPart {
		return types.CompletedPart{PartNumber: aws.Int32(number), ETag: etag}
	}

	for code, parts := range map[string][]types.CompletedPart{
		"InvalidPart":      {part(1, aws.String(`"not-its-etag"`))},
		"InvalidPartOrder": {part(2, second.ETag), part(1, first.ETag)},
	} {
		_, err = client.CompleteMultipartUpload(ctx, &s3.CompleteMultipartUploadInput{
			Bucket: bucket, Key: key, UploadId: upload.UploadId,
			MultipartUpload: &types.CompletedMultipartUpload{Parts: parts},
		})
		assertS3Error(t, err, code, http.StatusBadRequest)
	}

	_, err = client.CompleteMultipartUpload(ctx, &s3.CompleteMultipartUploadInput{
		Bucket: bucket, Key: key, UploadId: upload.UploadId,
		MultipartUpload: &types.CompletedMultipartUpload{Parts: []types.CompletedPart{part(1, first.ETag), part(1, first.ETag)}},
	})
	assertS3Error(t, err, "InvalidPartOrder", http.StatusBadRequest)
}

func TestS3_MultipartUpload_AbortUpload(t *testing.T) {
	client := newS3Client(t)
	ctx := t.Context()
	bucketName := "test-multipart-abort"
	key := "aborted-file.bin"

	// Create bucket
	_, err := client.CreateBucket(ctx, &s3.CreateBucketInput{
		Bucket: aws.String(bucketName),
	})
	if err != nil {
		t.Fatalf("failed to create bucket: %v", err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteBucket(context.Background(), &s3.DeleteBucketInput{
			Bucket: aws.String(bucketName),
		})
	})

	// Create multipart upload
	createResult, err := client.CreateMultipartUpload(ctx, &s3.CreateMultipartUploadInput{
		Bucket: aws.String(bucketName),
		Key:    aws.String(key),
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("UploadId", "ResultMetadata")).Assert(t.Name()+"_create", createResult)

	uploadID := createResult.UploadId

	// Upload a part
	_, err = client.UploadPart(ctx, &s3.UploadPartInput{
		Bucket:     aws.String(bucketName),
		Key:        aws.String(key),
		UploadId:   uploadID,
		PartNumber: aws.Int32(1),
		Body:       strings.NewReader("test data"),
	})
	if err != nil {
		t.Fatalf("failed to upload part: %v", err)
	}

	// Abort the upload
	_, err = client.AbortMultipartUpload(context.Background(), &s3.AbortMultipartUploadInput{
		Bucket:   aws.String(bucketName),
		Key:      aws.String(key),
		UploadId: uploadID,
	})
	if err != nil {
		t.Fatalf("failed to abort multipart upload: %v", err)
	}

	// Verify the upload is aborted by trying to list parts
	_, err = client.ListParts(ctx, &s3.ListPartsInput{
		Bucket:   aws.String(bucketName),
		Key:      aws.String(key),
		UploadId: uploadID,
	})
	assertS3Error(t, err, "NoSuchUpload", http.StatusNotFound)
}

// Versioning Tests

func TestS3_Versioning_PutAndGetBucketVersioning(t *testing.T) {
	client := newS3Client(t)
	ctx := t.Context()
	bucketName := "test-versioning-config"

	// Create bucket
	_, err := client.CreateBucket(ctx, &s3.CreateBucketInput{
		Bucket: aws.String(bucketName),
	})
	if err != nil {
		t.Fatalf("failed to create bucket: %v", err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteBucket(context.Background(), &s3.DeleteBucketInput{
			Bucket: aws.String(bucketName),
		})
	})

	// Get versioning status (should be empty initially)
	result, err := client.GetBucketVersioning(ctx, &s3.GetBucketVersioningInput{
		Bucket: aws.String(bucketName),
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_initial", result)

	// Enable versioning
	_, err = client.PutBucketVersioning(ctx, &s3.PutBucketVersioningInput{
		Bucket: aws.String(bucketName),
		VersioningConfiguration: &types.VersioningConfiguration{
			Status: types.BucketVersioningStatusEnabled,
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Verify versioning is enabled
	result, err = client.GetBucketVersioning(ctx, &s3.GetBucketVersioningInput{
		Bucket: aws.String(bucketName),
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_enabled", result)

	// Suspend versioning
	_, err = client.PutBucketVersioning(ctx, &s3.PutBucketVersioningInput{
		Bucket: aws.String(bucketName),
		VersioningConfiguration: &types.VersioningConfiguration{
			Status: types.BucketVersioningStatusSuspended,
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Verify versioning is suspended
	result, err = client.GetBucketVersioning(ctx, &s3.GetBucketVersioningInput{
		Bucket: aws.String(bucketName),
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_suspended", result)
}

// Object Lock Tests

func TestS3_ObjectLock_PutAndGetConfiguration(t *testing.T) {
	client := newS3Client(t)
	ctx := t.Context()
	bucketName := "test-object-lock-config"

	_, err := client.CreateBucket(ctx, &s3.CreateBucketInput{
		Bucket: aws.String(bucketName),
	})
	if err != nil {
		t.Fatalf("failed to create bucket: %v", err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteBucket(context.Background(), &s3.DeleteBucketInput{
			Bucket: aws.String(bucketName),
		})
	})

	// Object Lock requires versioning to be enabled on the bucket.
	_, err = client.PutBucketVersioning(ctx, &s3.PutBucketVersioningInput{
		Bucket: aws.String(bucketName),
		VersioningConfiguration: &types.VersioningConfiguration{
			Status: types.BucketVersioningStatusEnabled,
		},
	})
	if err != nil {
		t.Fatalf("failed to enable versioning: %v", err)
	}

	// Terraform reads this code as "not configured".
	_, err = client.GetObjectLockConfiguration(ctx, &s3.GetObjectLockConfigurationInput{
		Bucket: aws.String(bucketName),
	})
	assertS3ErrorCode(t, err, "ObjectLockConfigurationNotFoundError")

	// Set the bucket default-retention configuration.
	_, err = client.PutObjectLockConfiguration(ctx, &s3.PutObjectLockConfigurationInput{
		Bucket: aws.String(bucketName),
		ObjectLockConfiguration: &types.ObjectLockConfiguration{
			ObjectLockEnabled: types.ObjectLockEnabledEnabled,
			Rule: &types.ObjectLockRule{
				DefaultRetention: &types.DefaultRetention{
					Mode: types.ObjectLockRetentionModeCompliance,
					Days: aws.Int32(365),
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("failed to put object lock configuration: %v", err)
	}

	// Verify the configuration roundtrips.
	result, err := client.GetObjectLockConfiguration(ctx, &s3.GetObjectLockConfigurationInput{
		Bucket: aws.String(bucketName),
	})
	if err != nil {
		t.Fatalf("failed to get object lock configuration: %v", err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_configured", result)
}

// setVersioning sets the versioning status of bucket.
func setVersioning(t *testing.T, client *s3.Client, bucket string, status types.BucketVersioningStatus) {
	t.Helper()

	if _, err := client.PutBucketVersioning(t.Context(), &s3.PutBucketVersioningInput{
		Bucket:                  aws.String(bucket),
		VersioningConfiguration: &types.VersioningConfiguration{Status: status},
	}); err != nil {
		t.Fatalf("PutBucketVersioning: %v", err)
	}
}

// Deleting a key of a versioned bucket hides it behind a delete marker, and
// deleting versions makes the newest of those left current.
func TestS3_Versioning_DeleteObject(t *testing.T) {
	client := newS3Client(t)
	ctx := t.Context()
	bucket := aws.String("test-versioning-delete")
	key := aws.String("key")

	if _, err := client.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: bucket}); err != nil {
		t.Fatalf("failed to create bucket: %v", err)
	}

	t.Cleanup(func() { cleanupBucketVersions(t, client, *bucket) })

	setVersioning(t, client, *bucket, types.BucketVersioningStatusEnabled)

	put := func(body string) *string {
		t.Helper()

		out, err := client.PutObject(ctx, &s3.PutObjectInput{Bucket: bucket, Key: key, Body: strings.NewReader(body)})
		if err != nil {
			t.Fatalf("PutObject: %v", err)
		}

		return out.VersionId
	}
	deleteVersion := func(versionID *string) *s3.DeleteObjectOutput {
		t.Helper()

		out, err := client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: bucket, Key: key, VersionId: versionID})
		if err != nil {
			t.Fatalf("DeleteObject: %v", err)
		}

		return out
	}
	// assertCurrent requires the key to read as want, or to be absent if want
	// is empty, both from GetObject and in the listing.
	assertCurrent := func(want string) {
		t.Helper()

		listed, err := client.ListObjectsV2(ctx, &s3.ListObjectsV2Input{Bucket: bucket})
		if err != nil || (len(listed.Contents) == 1) != (want != "") {
			t.Errorf("listed %d objects (err %v), want body %q", len(listed.Contents), err, want)
		}

		got, err := client.GetObject(ctx, &s3.GetObjectInput{Bucket: bucket, Key: key})
		if want == "" {
			assertS3ErrorCode(t, err, "NoSuchKey")

			return
		}

		if err != nil {
			t.Fatalf("GetObject: %v", err)
		}

		defer got.Body.Close()

		if body, _ := io.ReadAll(got.Body); string(body) != want {
			t.Errorf("body = %q, want %q", body, want)
		}
	}

	first, second := put("first"), put("second")

	marker := deleteVersion(nil)
	if !aws.ToBool(marker.DeleteMarker) || aws.ToString(marker.VersionId) == "" {
		t.Errorf("DeleteObject = marker %v, version %q", aws.ToBool(marker.DeleteMarker), aws.ToString(marker.VersionId))
	}

	assertCurrent("")
	deleteVersion(marker.VersionId)
	assertCurrent("second")
	deleteVersion(second)
	assertCurrent("first")
	deleteVersion(first)
	assertCurrent("")

	// While suspended, deleting removes the "null" version.
	setVersioning(t, client, *bucket, types.BucketVersioningStatusSuspended)
	put("null version")
	deleteVersion(nil)
	assertCurrent("")

	versions, err := client.ListObjectVersions(ctx, &s3.ListObjectVersionsInput{Bucket: bucket})
	if err != nil || len(versions.Versions) != 0 {
		t.Errorf("versions left = %v (err %v), want none", versions, err)
	}
}

// DeleteObjects reports each key, with the delete marker it made or the version
// it removed, unless the request is quiet.
func TestS3_DeleteObjects(t *testing.T) {
	client := newS3Client(t)
	ctx := t.Context()
	bucket := aws.String("test-delete-objects-bucket")
	g := golden.New(t, golden.WithIgnoreFields("VersionId", "DeleteMarkerVersionId", "ResultMetadata"))

	if _, err := client.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: bucket}); err != nil {
		t.Fatalf("failed to create bucket: %v", err)
	}

	t.Cleanup(func() { cleanupBucketVersions(t, client, *bucket) })

	setVersioning(t, client, *bucket, types.BucketVersioningStatusEnabled)

	var versions []*string

	for _, key := range []string{"marked", "removed", "quiet"} {
		out, err := client.PutObject(ctx, &s3.PutObjectInput{Bucket: bucket, Key: aws.String(key), Body: strings.NewReader("x")})
		if err != nil {
			t.Fatalf("PutObject: %v", err)
		}

		versions = append(versions, out.VersionId)
	}

	deleted, err := client.DeleteObjects(ctx, &s3.DeleteObjectsInput{Bucket: bucket, Delete: &types.Delete{
		Objects: []types.ObjectIdentifier{{Key: aws.String("marked")}, {Key: aws.String("removed"), VersionId: versions[1]}},
	}})
	if err != nil {
		t.Fatalf("DeleteObjects: %v", err)
	}

	g.Assert(t.Name(), deleted)

	if len(deleted.Deleted) == 0 || aws.ToString(deleted.Deleted[0].DeleteMarkerVersionId) == "" {
		t.Errorf("Deleted = %v, want the version of the delete marker made", deleted.Deleted)
	}

	quiet, err := client.DeleteObjects(ctx, &s3.DeleteObjectsInput{Bucket: bucket, Delete: &types.Delete{
		Objects: []types.ObjectIdentifier{{Key: aws.String("quiet")}}, Quiet: aws.Bool(true),
	}})
	if err != nil || len(quiet.Deleted) != 0 || len(quiet.Errors) != 0 {
		t.Errorf("quiet DeleteObjects = %v (err %v), want nothing reported", quiet, err)
	}

	left, err := client.ListObjectVersions(ctx, &s3.ListObjectVersionsInput{Bucket: bucket})
	if err != nil {
		t.Fatalf("ListObjectVersions: %v", err)
	}

	var keys []string
	for _, v := range left.Versions {
		keys = append(keys, aws.ToString(v.Key))
	}

	slices.Sort(keys)

	if !slices.Equal(keys, []string{"marked", "quiet"}) || len(left.DeleteMarkers) != 2 {
		t.Errorf("left versions of %q and %d markers, want marked and quiet with a marker each", keys, len(left.DeleteMarkers))
	}
}

// Keys that differ only by empty, "." or ".." segments, a leading or trailing
// slash, or their encoding are stored, listed, read, copied and deleted as
// distinct objects.
func TestS3_KeysStayDistinct(t *testing.T) {
	client := newS3Client(t)
	ctx := t.Context()
	bucket := aws.String("test-distinct-keys")
	keys := []string{
		"a/b", "dir/", "/lead", "a//b", "a/./b", "a/../b",
		"a b", "a+b", "a%20b", "a%2Fb", "100%", "what?", "日本語/ключ", "🐧", "ünï/ /+/ ",
	}
	copyKey := "copy//of/./a//b"

	if _, err := client.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: bucket}); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		for _, key := range append(keys, copyKey) {
			_, _ = client.DeleteObject(context.Background(), &s3.DeleteObjectInput{Bucket: bucket, Key: aws.String(key)})
		}

		_, _ = client.DeleteBucket(context.Background(), &s3.DeleteBucketInput{Bucket: bucket})
	})

	// assertBody requires key to hold the body of the key it was put under.
	assertBody := func(key, of string) {
		t.Helper()

		got, err := client.GetObject(ctx, &s3.GetObjectInput{Bucket: bucket, Key: aws.String(key)})
		if err != nil {
			t.Fatalf("GetObject(%q): %v", key, err)
		}

		defer got.Body.Close()

		if body, _ := io.ReadAll(got.Body); string(body) != "body of "+of {
			t.Errorf("GetObject(%q) body = %q", key, body)
		}
	}
	listKeys := func() []string {
		t.Helper()

		listed, err := client.ListObjectsV2(ctx, &s3.ListObjectsV2Input{Bucket: bucket})
		if err != nil {
			t.Fatal(err)
		}

		var keys []string
		for _, obj := range listed.Contents {
			keys = append(keys, aws.ToString(obj.Key))
		}

		return keys
	}

	for _, key := range keys {
		if _, err := client.PutObject(ctx, &s3.PutObjectInput{
			Bucket: bucket, Key: aws.String(key), Body: strings.NewReader("body of " + key),
		}); err != nil {
			t.Fatalf("PutObject(%q): %v", key, err)
		}
	}

	wantKeys := slices.Sorted(slices.Values(keys))
	if got := listKeys(); !slices.Equal(got, wantKeys) {
		t.Fatalf("listed keys = %q, want %q", got, wantKeys)
	}

	for _, key := range keys {
		assertBody(key, key)
	}

	if _, err := client.CopyObject(ctx, &s3.CopyObjectInput{
		Bucket: bucket, Key: aws.String(copyKey), CopySource: aws.String(*bucket + "/a//b"),
	}); err != nil {
		t.Fatalf("CopyObject: %v", err)
	}

	assertBody(copyKey, "a//b")

	for _, key := range append(keys, copyKey) {
		if _, err := client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: bucket, Key: aws.String(key)}); err != nil {
			t.Fatalf("DeleteObject(%q): %v", key, err)
		}
	}

	if got := listKeys(); len(got) != 0 {
		t.Errorf("keys left after delete: %q", got)
	}
}

func TestS3_PublicAccessBlock(t *testing.T) {
	client := newS3Client(t)
	ctx := t.Context()
	bucket := "test-pab-bucket"

	if _, err := client.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: aws.String(bucket)}); err != nil {
		t.Fatalf("failed to create bucket: %v", err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteBucket(context.Background(), &s3.DeleteBucketInput{Bucket: aws.String(bucket)})
	})

	if _, err := client.PutPublicAccessBlock(ctx, &s3.PutPublicAccessBlockInput{
		Bucket: aws.String(bucket),
		PublicAccessBlockConfiguration: &types.PublicAccessBlockConfiguration{
			BlockPublicAcls:       aws.Bool(true),
			IgnorePublicAcls:      aws.Bool(true),
			BlockPublicPolicy:     aws.Bool(true),
			RestrictPublicBuckets: aws.Bool(true),
		},
	}); err != nil {
		t.Fatalf("failed to put public access block: %v", err)
	}

	getResult, err := client.GetPublicAccessBlock(ctx, &s3.GetPublicAccessBlockInput{
		Bucket: aws.String(bucket),
	})
	if err != nil {
		t.Fatalf("failed to get public access block: %v", err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_get", getResult)

	if _, err := client.DeletePublicAccessBlock(ctx, &s3.DeletePublicAccessBlockInput{
		Bucket: aws.String(bucket),
	}); err != nil {
		t.Fatalf("failed to delete public access block: %v", err)
	}

	_, err = client.GetPublicAccessBlock(ctx, &s3.GetPublicAccessBlockInput{Bucket: aws.String(bucket)})
	assertS3Error(t, err, "NoSuchPublicAccessBlockConfiguration", http.StatusNotFound)
}

func TestS3_BucketEncryption(t *testing.T) {
	client := newS3Client(t)
	ctx := t.Context()
	bucket := "test-sse-bucket"

	if _, err := client.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: aws.String(bucket)}); err != nil {
		t.Fatalf("failed to create bucket: %v", err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteBucket(context.Background(), &s3.DeleteBucketInput{Bucket: aws.String(bucket)})
	})

	if _, err := client.PutBucketEncryption(ctx, &s3.PutBucketEncryptionInput{
		Bucket: aws.String(bucket),
		ServerSideEncryptionConfiguration: &types.ServerSideEncryptionConfiguration{
			Rules: []types.ServerSideEncryptionRule{
				{
					ApplyServerSideEncryptionByDefault: &types.ServerSideEncryptionByDefault{
						SSEAlgorithm: types.ServerSideEncryptionAes256,
					},
					BucketKeyEnabled: aws.Bool(true),
				},
			},
		},
	}); err != nil {
		t.Fatalf("failed to put bucket encryption: %v", err)
	}

	getResult, err := client.GetBucketEncryption(ctx, &s3.GetBucketEncryptionInput{
		Bucket: aws.String(bucket),
	})
	if err != nil {
		t.Fatalf("failed to get bucket encryption: %v", err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_get", getResult)

	if _, err := client.DeleteBucketEncryption(ctx, &s3.DeleteBucketEncryptionInput{
		Bucket: aws.String(bucket),
	}); err != nil {
		t.Fatalf("failed to delete bucket encryption: %v", err)
	}

	if _, err := client.GetBucketEncryption(ctx, &s3.GetBucketEncryptionInput{
		Bucket: aws.String(bucket),
	}); err == nil {
		t.Fatal("expected ServerSideEncryptionConfigurationNotFoundError after delete, got nil")
	}
}

func TestS3_BucketSubresourceStubs_DefaultResponses(t *testing.T) {
	client := newS3Client(t)
	ctx := t.Context()
	bucket := "test-subresource-defaults"

	if _, err := client.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: aws.String(bucket)}); err != nil {
		t.Fatalf("failed to create bucket: %v", err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteBucket(context.Background(), &s3.DeleteBucketInput{Bucket: aws.String(bucket)})
	})

	if _, err := client.GetBucketAcl(ctx, &s3.GetBucketAclInput{Bucket: aws.String(bucket)}); err != nil {
		t.Errorf("GetBucketAcl: unexpected error: %v", err)
	}

	loc, err := client.GetBucketLocation(ctx, &s3.GetBucketLocationInput{Bucket: aws.String(bucket)})
	if err != nil {
		t.Errorf("GetBucketLocation: unexpected error: %v", err)
	} else if string(loc.LocationConstraint) != "us-east-1" {
		t.Errorf("LocationConstraint = %q, want %q", loc.LocationConstraint, "us-east-1")
	}

	if _, err := client.GetBucketLogging(ctx, &s3.GetBucketLoggingInput{Bucket: aws.String(bucket)}); err != nil {
		t.Errorf("GetBucketLogging: unexpected error: %v", err)
	}

	if _, err := client.GetBucketAccelerateConfiguration(ctx, &s3.GetBucketAccelerateConfigurationInput{Bucket: aws.String(bucket)}); err != nil {
		t.Errorf("GetBucketAccelerateConfiguration: unexpected error: %v", err)
	}

	pay, err := client.GetBucketRequestPayment(ctx, &s3.GetBucketRequestPaymentInput{Bucket: aws.String(bucket)})
	if err != nil {
		t.Errorf("GetBucketRequestPayment: unexpected error: %v", err)
	} else if string(pay.Payer) != "BucketOwner" {
		t.Errorf("Payer = %q, want %q", pay.Payer, "BucketOwner")
	}
}

func TestS3_BucketSubresourceStubs_NoSuchErrors(t *testing.T) {
	client := newS3Client(t)
	ctx := t.Context()
	bucket := "test-subresource-nosuch"

	if _, err := client.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: aws.String(bucket)}); err != nil {
		t.Fatalf("failed to create bucket: %v", err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteBucket(context.Background(), &s3.DeleteBucketInput{Bucket: aws.String(bucket)})
	})

	cases := []struct {
		name string
		call func() error
	}{
		{"GetBucketPolicy", func() error {
			_, err := client.GetBucketPolicy(ctx, &s3.GetBucketPolicyInput{Bucket: aws.String(bucket)})

			return err
		}},
		{"GetBucketCors", func() error {
			_, err := client.GetBucketCors(ctx, &s3.GetBucketCorsInput{Bucket: aws.String(bucket)})

			return err
		}},
		{"GetBucketLifecycleConfiguration", func() error {
			_, err := client.GetBucketLifecycleConfiguration(ctx, &s3.GetBucketLifecycleConfigurationInput{Bucket: aws.String(bucket)})

			return err
		}},
		{"GetBucketWebsite", func() error {
			_, err := client.GetBucketWebsite(ctx, &s3.GetBucketWebsiteInput{Bucket: aws.String(bucket)})

			return err
		}},
		{"GetBucketReplication", func() error {
			_, err := client.GetBucketReplication(ctx, &s3.GetBucketReplicationInput{Bucket: aws.String(bucket)})

			return err
		}},
		{"GetBucketTagging", func() error {
			_, err := client.GetBucketTagging(ctx, &s3.GetBucketTaggingInput{Bucket: aws.String(bucket)})

			return err
		}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.call(); err == nil {
				t.Fatalf("%s: expected NoSuch* error, got nil", tc.name)
			}
		})
	}
}

// A bucket's CORS rules read back as put, and can be removed.
func TestS3_BucketCors(t *testing.T) {
	client := newS3Client(t)
	ctx := t.Context()
	bucket := "test-bucket-cors"

	// Create bucket.
	_, err := client.CreateBucket(ctx, &s3.CreateBucketInput{
		Bucket: aws.String(bucket),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteBucket(context.Background(), &s3.DeleteBucketInput{
			Bucket: aws.String(bucket),
		})
	})

	// GetBucketCors before setting should return error.
	_, err = client.GetBucketCors(ctx, &s3.GetBucketCorsInput{
		Bucket: aws.String(bucket),
	})
	assertS3ErrorCode(t, err, "NoSuchCORSConfiguration")

	// PutBucketCors.
	_, err = client.PutBucketCors(ctx, &s3.PutBucketCorsInput{
		Bucket: aws.String(bucket),
		CORSConfiguration: &types.CORSConfiguration{
			CORSRules: []types.CORSRule{
				{
					AllowedHeaders: []string{"*"},
					AllowedMethods: []string{"GET", "PUT"},
					AllowedOrigins: []string{"https://example.com"},
					ExposeHeaders:  []string{"ETag"},
					MaxAgeSeconds:  aws.Int32(300),
				},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	// GetBucketCors after setting should return the CORS rules.
	getOutput, err := client.GetBucketCors(ctx, &s3.GetBucketCorsInput{
		Bucket: aws.String(bucket),
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name(), getOutput)

	for range 2 {
		if _, err := client.DeleteBucketCors(ctx, &s3.DeleteBucketCorsInput{Bucket: aws.String(bucket)}); err != nil {
			t.Fatalf("DeleteBucketCors: %v", err)
		}
	}

	_, err = client.GetBucketCors(ctx, &s3.GetBucketCorsInput{Bucket: aws.String(bucket)})
	assertS3ErrorCode(t, err, "NoSuchCORSConfiguration")

	_, err = client.DeleteBucketCors(ctx, &s3.DeleteBucketCorsInput{Bucket: aws.String("test-bucket-cors-no-bucket")})
	assertS3ErrorCode(t, err, "NoSuchBucket")
}

// postPresignedForm performs a multipart/form-data POST upload using the URL
// and form fields returned by PresignPostObject, plus any extra form fields
// (e.g. success_action_status) the caller wants to include.
func postPresignedForm(t *testing.T, presigned *s3.PresignedPostRequest, content []byte, extraFields map[string]string) *http.Response {
	t.Helper()

	var body bytes.Buffer

	writer := multipart.NewWriter(&body)

	for k, v := range presigned.Values {
		if err := writer.WriteField(k, v); err != nil {
			t.Fatalf("failed to write field %s: %v", k, err)
		}
	}

	for k, v := range extraFields {
		if err := writer.WriteField(k, v); err != nil {
			t.Fatalf("failed to write extra field %s: %v", k, err)
		}
	}

	part, err := writer.CreateFormFile("file", "upload.txt")
	if err != nil {
		t.Fatalf("failed to create file part: %v", err)
	}

	if _, err := part.Write(content); err != nil {
		t.Fatalf("failed to write file content: %v", err)
	}

	if err := writer.Close(); err != nil {
		t.Fatalf("failed to close multipart writer: %v", err)
	}

	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, presigned.URL, &body)
	if err != nil {
		t.Fatalf("failed to create POST request: %v", err)
	}

	req.Header.Set("Content-Type", writer.FormDataContentType())

	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("failed to POST form: %v", err)
	}

	return resp
}

// A presigned POST stores the file with the tags and metadata of the form, and
// answers as success_action_status or success_action_redirect ask.
func TestS3_PresignedPost_PutObject(t *testing.T) {
	client := newS3Client(t)
	ctx := t.Context()
	bucket := "test-presigned-post-object"
	key := "test-presigned-post-key.txt"
	content := []byte("Hello, presigned POST!")

	if _, err := client.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: aws.String(bucket)}); err != nil {
		t.Fatalf("failed to create bucket: %v", err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteObject(context.Background(), &s3.DeleteObjectInput{Bucket: aws.String(bucket), Key: aws.String(key)})
		_, _ = client.DeleteBucket(context.Background(), &s3.DeleteBucketInput{Bucket: aws.String(bucket)})
	})

	// post submits the form with fields, each covered by a condition.
	post := func(fields map[string]string) (*http.Response, string) {
		t.Helper()

		var conditions []any
		for name, value := range fields {
			conditions = append(conditions, map[string]string{name: value})
		}

		resp := postPresignedForm(t, presignPost(t, bucket, key, conditions...), content, fields)
		defer resp.Body.Close()

		body, _ := io.ReadAll(resp.Body)

		return resp, string(body)
	}

	resp, body := post(map[string]string{
		"x-amz-meta-owner": "eric",
		"tagging":          "<Tagging><TagSet><Tag><Key>env</Key><Value>dev</Value></Tag></TagSet></Tagging>",
	})
	if resp.StatusCode != http.StatusNoContent || resp.Header.Get("ETag") == "" {
		t.Fatalf("POST = %d, ETag %q: %s", resp.StatusCode, resp.Header.Get("ETag"), body)
	}

	stored, err := client.GetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(bucket), Key: aws.String(key)})
	if err != nil {
		t.Fatalf("failed to get object: %v", err)
	}

	defer stored.Body.Close()

	if got, _ := io.ReadAll(stored.Body); !bytes.Equal(got, content) || stored.Metadata["owner"] != "eric" {
		t.Errorf("stored %q with metadata %v", got, stored.Metadata)
	}

	tags, err := client.GetObjectTagging(ctx, &s3.GetObjectTaggingInput{Bucket: aws.String(bucket), Key: aws.String(key)})
	if err != nil || len(tags.TagSet) != 1 {
		t.Errorf("tags = %v (err %v), want env=dev", tags, err)
	}

	if resp, body := post(map[string]string{"success_action_status": "200"}); resp.StatusCode != http.StatusOK || body != "" {
		t.Errorf("success_action_status 200 = %d %q", resp.StatusCode, body)
	}

	resp, _ = post(map[string]string{"success_action_redirect": "http://localhost/done"})
	if resp.StatusCode != http.StatusSeeOther || !strings.HasPrefix(resp.Header.Get("Location"), "http://localhost/done?") {
		t.Errorf("success_action_redirect = %d to %q", resp.StatusCode, resp.Header.Get("Location"))
	}

	resp, body = post(map[string]string{"success_action_status": "201"})

	var created struct {
		XMLName  xml.Name `xml:"PostResponse"`
		Location string   `xml:"Location"`
		Bucket   string   `xml:"Bucket"`
		Key      string   `xml:"Key"`
		ETag     string   `xml:"ETag"`
	}

	if err := xml.Unmarshal([]byte(body), &created); err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("success_action_status 201 = %d %q (err %v)", resp.StatusCode, body, err)
	}

	if created.Location != testEndpoint()+"/"+bucket+"/"+key || created.Bucket != bucket || created.Key != key || created.ETag == "" {
		t.Errorf("PostResponse = %+v", created)
	}
}

func TestS3_BucketAcl(t *testing.T) {
	client := newS3Client(t)
	ctx := t.Context()
	bucket := "test-bucket-acl"

	if _, err := client.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: aws.String(bucket)}); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteBucket(context.Background(), &s3.DeleteBucketInput{Bucket: aws.String(bucket)})
	})

	// Default ACL before any PutBucketAcl.
	defOut, err := client.GetBucketAcl(ctx, &s3.GetBucketAclInput{Bucket: aws.String(bucket)})
	if err != nil {
		t.Fatalf("GetBucketAcl (default): %v", err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_default", defOut)

	// PutBucketAcl with an explicit policy round-trips through GetBucketAcl.
	if _, err := client.PutBucketAcl(ctx, &s3.PutBucketAclInput{
		Bucket: aws.String(bucket),
		AccessControlPolicy: &types.AccessControlPolicy{
			Owner: &types.Owner{ID: aws.String("custom-owner"), DisplayName: aws.String("custom")},
			Grants: []types.Grant{
				{
					Grantee:    &types.Grantee{Type: types.TypeCanonicalUser, ID: aws.String("custom-owner"), DisplayName: aws.String("custom")},
					Permission: types.PermissionFullControl,
				},
				{
					Grantee:    &types.Grantee{Type: types.TypeGroup, URI: aws.String("http://acs.amazonaws.com/groups/global/AllUsers")},
					Permission: types.PermissionRead,
				},
			},
		},
	}); err != nil {
		t.Fatalf("PutBucketAcl: %v", err)
	}

	getOut, err := client.GetBucketAcl(ctx, &s3.GetBucketAclInput{Bucket: aws.String(bucket)})
	if err != nil {
		t.Fatalf("GetBucketAcl (after put): %v", err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_get", getOut)

	// A canned ACL replaces the stored policy.
	if _, err := client.PutBucketAcl(ctx, &s3.PutBucketAclInput{
		Bucket: aws.String(bucket),
		ACL:    types.BucketCannedACLPrivate,
	}); err != nil {
		t.Fatalf("PutBucketAcl (canned): %v", err)
	}

	cannedOut, err := client.GetBucketAcl(ctx, &s3.GetBucketAclInput{Bucket: aws.String(bucket)})
	if err != nil {
		t.Fatalf("GetBucketAcl (canned): %v", err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_canned", cannedOut)
}

func TestS3_BucketAcl_Errors(t *testing.T) {
	client := newS3Client(t)
	ctx := t.Context()
	missing := "test-bucket-acl-no-bucket"

	_, err := client.GetBucketAcl(ctx, &s3.GetBucketAclInput{Bucket: aws.String(missing)})
	assertS3ErrorCode(t, err, "NoSuchBucket")

	_, err = client.PutBucketAcl(ctx, &s3.PutBucketAclInput{Bucket: aws.String(missing), ACL: types.BucketCannedACLPrivate})
	assertS3ErrorCode(t, err, "NoSuchBucket")

	// PutBucketAcl on a missing bucket must not create it.
	if _, err = client.HeadBucket(ctx, &s3.HeadBucketInput{Bucket: aws.String(missing)}); err == nil {
		t.Fatal("PutBucketAcl created the bucket")
	}
}

func TestS3_UnmodelledSubresources_DoNotFallThrough(t *testing.T) {
	client := newS3Client(t)
	ctx := t.Context()
	bucket := "test-unmodelled-subresources"
	key := "survivor"

	if _, err := client.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: aws.String(bucket)}); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteObject(context.Background(), &s3.DeleteObjectInput{Bucket: aws.String(bucket), Key: aws.String(key)})
		_, _ = client.DeleteBucket(context.Background(), &s3.DeleteBucketInput{Bucket: aws.String(bucket)})
	})

	// DeleteBucketReplication must not delete the (empty) bucket.
	_, err := client.DeleteBucketReplication(ctx, &s3.DeleteBucketReplicationInput{Bucket: aws.String(bucket)})
	assertS3ErrorCode(t, err, "NotImplemented")

	if _, err := client.HeadBucket(ctx, &s3.HeadBucketInput{Bucket: aws.String(bucket)}); err != nil {
		t.Fatalf("bucket deleted by DeleteBucketReplication: %v", err)
	}

	if _, err := client.PutObject(ctx, &s3.PutObjectInput{
		Bucket: aws.String(bucket),
		Key:    aws.String(key),
		Body:   strings.NewReader("original"),
	}); err != nil {
		t.Fatal(err)
	}

	// PutBucketOwnershipControls must not be taken for CreateBucket.
	_, err = client.PutBucketOwnershipControls(ctx, &s3.PutBucketOwnershipControlsInput{
		Bucket: aws.String(bucket),
		OwnershipControls: &types.OwnershipControls{
			Rules: []types.OwnershipControlsRule{{ObjectOwnership: types.ObjectOwnershipBucketOwnerEnforced}},
		},
	})
	assertS3ErrorCode(t, err, "NotImplemented")

	// PutObjectLegalHold must not overwrite the object with its XML body.
	_, err = client.PutObjectLegalHold(ctx, &s3.PutObjectLegalHoldInput{
		Bucket:    aws.String(bucket),
		Key:       aws.String(key),
		LegalHold: &types.ObjectLockLegalHold{Status: types.ObjectLockLegalHoldStatusOn},
	})
	assertS3ErrorCode(t, err, "NotImplemented")

	getOut, err := client.GetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(bucket), Key: aws.String(key)})
	if err != nil {
		t.Fatal(err)
	}

	body, _ := io.ReadAll(getOut.Body)
	if string(body) != "original" {
		t.Errorf("body = %q, want %q", string(body), "original")
	}
}
