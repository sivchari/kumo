//go:build integration

package integration

import (
	"bytes"
	"context"
	"encoding/xml"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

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

func TestS3_CreateAndDeleteBucket(t *testing.T) {
	client := newS3Client(t)
	ctx := t.Context()
	bucketName := "test-create-delete-bucket"

	// Create bucket
	_, err := client.CreateBucket(ctx, &s3.CreateBucketInput{
		Bucket: aws.String(bucketName),
	})
	if err != nil {
		t.Fatalf("failed to create bucket: %v", err)
	}

	// Head bucket to verify it exists
	_, err = client.HeadBucket(ctx, &s3.HeadBucketInput{
		Bucket: aws.String(bucketName),
	})
	if err != nil {
		t.Fatalf("failed to head bucket: %v", err)
	}

	// Delete bucket
	_, err = client.DeleteBucket(context.Background(), &s3.DeleteBucketInput{
		Bucket: aws.String(bucketName),
	})
	if err != nil {
		t.Fatalf("failed to delete bucket: %v", err)
	}
}

func TestS3_ListBuckets(t *testing.T) {
	client := newS3Client(t)
	ctx := t.Context()

	// Create a bucket first
	bucketName := "test-list-buckets"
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

	// List buckets
	result, err := client.ListBuckets(ctx, &s3.ListBucketsInput{})
	if err != nil {
		t.Fatalf("failed to list buckets: %v", err)
	}

	found := false
	for _, b := range result.Buckets {
		if *b.Name == bucketName {
			found = true

			break
		}
	}

	if !found {
		t.Errorf("bucket %s not found in list", bucketName)
	}
}

func TestS3_PutAndGetObject(t *testing.T) {
	client := newS3Client(t)
	ctx := t.Context()
	bucketName := "test-put-get-object"
	key := "test-key.txt"
	content := "Hello, awsim!"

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

	// Put object
	_, err = client.PutObject(ctx, &s3.PutObjectInput{
		Bucket: aws.String(bucketName),
		Key:    aws.String(key),
		Body:   bytes.NewReader([]byte(content)),
	})
	if err != nil {
		t.Fatalf("failed to put object: %v", err)
	}

	// Get object
	result, err := client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(bucketName),
		Key:    aws.String(key),
	})
	if err != nil {
		t.Fatalf("failed to get object: %v", err)
	}
	defer result.Body.Close()

	body, err := io.ReadAll(result.Body)
	if err != nil {
		t.Fatalf("failed to read body: %v", err)
	}

	if string(body) != content {
		t.Errorf("expected content %q, got %q", content, string(body))
	}
}

func TestS3_HeadObject(t *testing.T) {
	client := newS3Client(t)
	ctx := t.Context()
	bucketName := "test-head-object"
	key := "test-key.txt"
	content := "Hello, awsim!"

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

	// Put object
	_, err = client.PutObject(ctx, &s3.PutObjectInput{
		Bucket: aws.String(bucketName),
		Key:    aws.String(key),
		Body:   bytes.NewReader([]byte(content)),
	})
	if err != nil {
		t.Fatalf("failed to put object: %v", err)
	}

	// Head object
	result, err := client.HeadObject(ctx, &s3.HeadObjectInput{
		Bucket: aws.String(bucketName),
		Key:    aws.String(key),
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ContentLength", "ETag", "LastModified", "ResultMetadata")).Assert(t.Name(), result)
}

func TestS3_DeleteObject(t *testing.T) {
	client := newS3Client(t)
	ctx := t.Context()
	bucketName := "test-delete-object"
	key := "test-key.txt"
	content := "Hello, awsim!"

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

	// Put object
	_, err = client.PutObject(ctx, &s3.PutObjectInput{
		Bucket: aws.String(bucketName),
		Key:    aws.String(key),
		Body:   bytes.NewReader([]byte(content)),
	})
	if err != nil {
		t.Fatalf("failed to put object: %v", err)
	}

	// Delete object
	_, err = client.DeleteObject(context.Background(), &s3.DeleteObjectInput{
		Bucket: aws.String(bucketName),
		Key:    aws.String(key),
	})
	if err != nil {
		t.Fatalf("failed to delete object: %v", err)
	}

	// Verify object is deleted
	_, err = client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(bucketName),
		Key:    aws.String(key),
	})
	if err == nil {
		t.Error("expected error when getting deleted object, got nil")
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
}

func newS3PresignClient(t *testing.T) *s3.PresignClient {
	t.Helper()

	return s3.NewPresignClient(newS3Client(t))
}

func TestS3_PresignedURL_GetObject(t *testing.T) {
	client := newS3Client(t)
	presignClient := newS3PresignClient(t)
	ctx := t.Context()
	bucketName := "test-presigned-get-object"
	key := "test-presigned-key.txt"
	content := "Hello, presigned URL!"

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

	// Put object using regular client
	_, err = client.PutObject(ctx, &s3.PutObjectInput{
		Bucket: aws.String(bucketName),
		Key:    aws.String(key),
		Body:   bytes.NewReader([]byte(content)),
	})
	if err != nil {
		t.Fatalf("failed to put object: %v", err)
	}

	// Generate presigned URL for GetObject
	presignedReq, err := presignClient.PresignGetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(bucketName),
		Key:    aws.String(key),
	}, func(opts *s3.PresignOptions) {
		opts.Expires = 15 * time.Minute
	})
	if err != nil {
		t.Fatalf("failed to presign GetObject: %v", err)
	}

	// Use presigned URL to get the object
	resp, err := http.Get(presignedReq.URL)
	if err != nil {
		t.Fatalf("failed to GET presigned URL: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected status 200, got %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("failed to read response body: %v", err)
	}

	if string(body) != content {
		t.Errorf("expected content %q, got %q", content, string(body))
	}
}

func TestS3_PresignedURL_PutObject(t *testing.T) {
	client := newS3Client(t)
	presignClient := newS3PresignClient(t)
	ctx := t.Context()
	bucketName := "test-presigned-put-object"
	key := "test-presigned-put-key.txt"
	content := "Hello, presigned PUT!"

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

	// Generate presigned URL for PutObject
	presignedReq, err := presignClient.PresignPutObject(ctx, &s3.PutObjectInput{
		Bucket: aws.String(bucketName),
		Key:    aws.String(key),
	}, func(opts *s3.PresignOptions) {
		opts.Expires = 15 * time.Minute
	})
	if err != nil {
		t.Fatalf("failed to presign PutObject: %v", err)
	}

	// Use presigned URL to put the object
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, presignedReq.URL, bytes.NewReader([]byte(content)))
	if err != nil {
		t.Fatalf("failed to create PUT request: %v", err)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("failed to PUT presigned URL: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected status 200, got %d", resp.StatusCode)
	}

	// Verify object was uploaded using regular client
	result, err := client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(bucketName),
		Key:    aws.String(key),
	})
	if err != nil {
		t.Fatalf("failed to get object: %v", err)
	}
	defer result.Body.Close()

	body, err := io.ReadAll(result.Body)
	if err != nil {
		t.Fatalf("failed to read body: %v", err)
	}

	if string(body) != content {
		t.Errorf("expected content %q, got %q", content, string(body))
	}
}

func TestS3_PresignedURL_Expired(t *testing.T) {
	client := newS3Client(t)
	ctx := t.Context()
	bucketName := "test-presigned-expired"
	key := "test-expired-key.txt"
	content := "Hello, expired!"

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

	// Put object using regular client
	_, err = client.PutObject(ctx, &s3.PutObjectInput{
		Bucket: aws.String(bucketName),
		Key:    aws.String(key),
		Body:   bytes.NewReader([]byte(content)),
	})
	if err != nil {
		t.Fatalf("failed to put object: %v", err)
	}

	// Generate presigned URL with 1 second expiration
	presignClient := newS3PresignClient(t)
	presignedReq, err := presignClient.PresignGetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(bucketName),
		Key:    aws.String(key),
	}, func(opts *s3.PresignOptions) {
		opts.Expires = 1 * time.Second
	})
	if err != nil {
		t.Fatalf("failed to presign GetObject: %v", err)
	}

	// Expiry is monotonic, so poll until the server rejects the URL instead
	// of sleeping past the 1s expiration.
	waitFor(t, 10*time.Second, "presigned URL rejected after expiry", func() bool {
		resp, err := http.Get(presignedReq.URL)
		if err != nil {
			t.Fatalf("failed to GET presigned URL: %v", err)
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusForbidden {
			t.Fatalf("expected status 200 (not yet expired) or 403 (expired), got %d", resp.StatusCode)
		}

		return resp.StatusCode == http.StatusForbidden
	})
}

// TestS3_PresignedURL_KeysWithPathSegmentsAndReservedCharacters verifies that
// presigned PUT and GET URLs address the object the key names when the key
// holds empty, "." or ".." segments, a leading or trailing slash, or
// characters the SDK percent-encodes ("+", "!", "(", ")").
func TestS3_PresignedURL_KeysWithPathSegmentsAndReservedCharacters(t *testing.T) {
	client := newS3Client(t)
	presignClient := newS3PresignClient(t)
	ctx := t.Context()
	bucket := "test-presigned-path-segment-keys"
	keys := []string{"a//b", "a/./b", "a/../b", "/lead", "dir/", "plus+sign", "bang!", "(parens)", "x//(y)/../z+!"}

	if _, err := client.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: aws.String(bucket)}); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		for _, key := range keys {
			_, _ = client.DeleteObject(context.Background(), &s3.DeleteObjectInput{Bucket: aws.String(bucket), Key: aws.String(key)})
		}

		_, _ = client.DeleteBucket(context.Background(), &s3.DeleteBucketInput{Bucket: aws.String(bucket)})
	})

	for _, key := range keys {
		presigned, err := presignClient.PresignPutObject(ctx, &s3.PutObjectInput{Bucket: aws.String(bucket), Key: aws.String(key)})
		if err != nil {
			t.Fatalf("PresignPutObject(%q): %v", key, err)
		}

		if status, body := doPresigned(t, http.MethodPut, presigned.URL, "presigned body of "+key); status != http.StatusOK {
			t.Fatalf("presigned PUT %q (%s) = %d %s", key, presigned.URL, status, body)
		}
	}

	listed, err := client.ListObjectsV2(ctx, &s3.ListObjectsV2Input{Bucket: aws.String(bucket)})
	if err != nil {
		t.Fatal(err)
	}

	gotKeys := make([]string, 0, len(listed.Contents))
	for _, obj := range listed.Contents {
		gotKeys = append(gotKeys, aws.ToString(obj.Key))
	}

	wantKeys := slices.Sorted(slices.Values(keys))
	if !slices.Equal(gotKeys, wantKeys) {
		t.Fatalf("listed keys = %q, want %q", gotKeys, wantKeys)
	}

	for _, key := range keys {
		presigned, err := presignClient.PresignGetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(bucket), Key: aws.String(key)})
		if err != nil {
			t.Fatalf("PresignGetObject(%q): %v", key, err)
		}

		status, body := doPresigned(t, http.MethodGet, presigned.URL, "")
		if status != http.StatusOK || body != "presigned body of "+key {
			t.Errorf("presigned GET %q (%s) = %d %q, want 200 %q", key, presigned.URL, status, body, "presigned body of "+key)
		}
	}
}

// doPresigned sends a request to a presigned URL and returns the status and
// body of the response.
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
	if err == nil {
		t.Error("expected error when listing parts of aborted upload")
	}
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

	// GET before configuring should fail with ObjectLockConfigurationNotFoundError.
	_, err = client.GetObjectLockConfiguration(ctx, &s3.GetObjectLockConfigurationInput{
		Bucket: aws.String(bucketName),
	})
	if err == nil {
		t.Fatal("expected error for unconfigured object lock, got nil")
	}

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

func TestS3_Versioning_PutObjectWithVersioning(t *testing.T) {
	client := newS3Client(t)
	ctx := t.Context()
	bucketName := "test-versioning-put-object"
	key := "test-versioned-key.txt"

	// Create bucket
	_, err := client.CreateBucket(ctx, &s3.CreateBucketInput{
		Bucket: aws.String(bucketName),
	})
	if err != nil {
		t.Fatalf("failed to create bucket: %v", err)
	}

	t.Cleanup(func() {
		// List and delete all versions
		versions, _ := client.ListObjectVersions(context.Background(), &s3.ListObjectVersionsInput{
			Bucket: aws.String(bucketName),
		})
		if versions != nil {
			for _, v := range versions.Versions {
				_, _ = client.DeleteObject(context.Background(), &s3.DeleteObjectInput{
					Bucket:    aws.String(bucketName),
					Key:       v.Key,
					VersionId: v.VersionId,
				})
			}
			for _, dm := range versions.DeleteMarkers {
				_, _ = client.DeleteObject(context.Background(), &s3.DeleteObjectInput{
					Bucket:    aws.String(bucketName),
					Key:       dm.Key,
					VersionId: dm.VersionId,
				})
			}
		}
		_, _ = client.DeleteBucket(context.Background(), &s3.DeleteBucketInput{
			Bucket: aws.String(bucketName),
		})
	})

	// Enable versioning
	_, err = client.PutBucketVersioning(ctx, &s3.PutBucketVersioningInput{
		Bucket: aws.String(bucketName),
		VersioningConfiguration: &types.VersioningConfiguration{
			Status: types.BucketVersioningStatusEnabled,
		},
	})
	if err != nil {
		t.Fatalf("failed to enable versioning: %v", err)
	}

	// Put first version
	putResult1, err := client.PutObject(ctx, &s3.PutObjectInput{
		Bucket: aws.String(bucketName),
		Key:    aws.String(key),
		Body:   bytes.NewReader([]byte("version 1")),
	})
	if err != nil {
		t.Fatalf("failed to put object v1: %v", err)
	}

	if putResult1.VersionId == nil || *putResult1.VersionId == "" {
		t.Error("expected version ID for first put, got empty")
	}

	// Put second version
	putResult2, err := client.PutObject(ctx, &s3.PutObjectInput{
		Bucket: aws.String(bucketName),
		Key:    aws.String(key),
		Body:   bytes.NewReader([]byte("version 2")),
	})
	if err != nil {
		t.Fatalf("failed to put object v2: %v", err)
	}

	if putResult2.VersionId == nil || *putResult2.VersionId == "" {
		t.Error("expected version ID for second put, got empty")
	}

	if *putResult1.VersionId == *putResult2.VersionId {
		t.Error("expected different version IDs for different puts")
	}

	// Get latest version (should be v2)
	getResult, err := client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(bucketName),
		Key:    aws.String(key),
	})
	if err != nil {
		t.Fatalf("failed to get object: %v", err)
	}
	defer getResult.Body.Close()

	body, _ := io.ReadAll(getResult.Body)
	if string(body) != "version 2" {
		t.Errorf("expected 'version 2', got %q", string(body))
	}

	// Get first version by version ID
	getResult1, err := client.GetObject(ctx, &s3.GetObjectInput{
		Bucket:    aws.String(bucketName),
		Key:       aws.String(key),
		VersionId: putResult1.VersionId,
	})
	if err != nil {
		t.Fatalf("failed to get object v1 by version ID: %v", err)
	}
	defer getResult1.Body.Close()

	body1, _ := io.ReadAll(getResult1.Body)
	if string(body1) != "version 1" {
		t.Errorf("expected 'version 1', got %q", string(body1))
	}
}

func TestS3_Versioning_DeleteObjectCreatesDeleteMarker(t *testing.T) {
	client := newS3Client(t)
	ctx := t.Context()
	bucketName := "test-versioning-delete-marker"
	key := "test-delete-marker-key.txt"

	// Create bucket
	_, err := client.CreateBucket(ctx, &s3.CreateBucketInput{
		Bucket: aws.String(bucketName),
	})
	if err != nil {
		t.Fatalf("failed to create bucket: %v", err)
	}

	t.Cleanup(func() {
		// List and delete all versions
		versions, _ := client.ListObjectVersions(context.Background(), &s3.ListObjectVersionsInput{
			Bucket: aws.String(bucketName),
		})
		if versions != nil {
			for _, v := range versions.Versions {
				_, _ = client.DeleteObject(context.Background(), &s3.DeleteObjectInput{
					Bucket:    aws.String(bucketName),
					Key:       v.Key,
					VersionId: v.VersionId,
				})
			}
			for _, dm := range versions.DeleteMarkers {
				_, _ = client.DeleteObject(context.Background(), &s3.DeleteObjectInput{
					Bucket:    aws.String(bucketName),
					Key:       dm.Key,
					VersionId: dm.VersionId,
				})
			}
		}
		_, _ = client.DeleteBucket(context.Background(), &s3.DeleteBucketInput{
			Bucket: aws.String(bucketName),
		})
	})

	// Enable versioning
	_, err = client.PutBucketVersioning(ctx, &s3.PutBucketVersioningInput{
		Bucket: aws.String(bucketName),
		VersioningConfiguration: &types.VersioningConfiguration{
			Status: types.BucketVersioningStatusEnabled,
		},
	})
	if err != nil {
		t.Fatalf("failed to enable versioning: %v", err)
	}

	// Put object
	putResult, err := client.PutObject(ctx, &s3.PutObjectInput{
		Bucket: aws.String(bucketName),
		Key:    aws.String(key),
		Body:   bytes.NewReader([]byte("content")),
	})
	if err != nil {
		t.Fatalf("failed to put object: %v", err)
	}

	// Delete object (should create delete marker)
	deleteResult, err := client.DeleteObject(context.Background(), &s3.DeleteObjectInput{
		Bucket: aws.String(bucketName),
		Key:    aws.String(key),
	})
	if err != nil {
		t.Fatalf("failed to delete object: %v", err)
	}

	if deleteResult.DeleteMarker == nil || !*deleteResult.DeleteMarker {
		t.Error("expected delete marker to be true")
	}

	if deleteResult.VersionId == nil || *deleteResult.VersionId == "" {
		t.Error("expected version ID for delete marker")
	}

	// Try to get object (should fail with 404)
	_, err = client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(bucketName),
		Key:    aws.String(key),
	})
	if err == nil {
		t.Error("expected error when getting deleted object, got nil")
	}

	// Get object by original version ID (should succeed)
	getResult, err := client.GetObject(ctx, &s3.GetObjectInput{
		Bucket:    aws.String(bucketName),
		Key:       aws.String(key),
		VersionId: putResult.VersionId,
	})
	if err != nil {
		t.Fatalf("failed to get object by version ID: %v", err)
	}
	defer getResult.Body.Close()

	body, _ := io.ReadAll(getResult.Body)
	if string(body) != "content" {
		t.Errorf("expected 'content', got %q", string(body))
	}
}

func TestS3_MultipartUpload_ListMultipartUploads(t *testing.T) {
	client := newS3Client(t)
	ctx := t.Context()
	bucketName := "test-list-multipart"
	key1 := "file1.bin"
	key2 := "file2.bin"

	// Create bucket
	_, err := client.CreateBucket(ctx, &s3.CreateBucketInput{
		Bucket: aws.String(bucketName),
	})
	if err != nil {
		t.Fatalf("failed to create bucket: %v", err)
	}

	t.Cleanup(func() {
		// Abort any in-progress uploads
		uploads, _ := client.ListMultipartUploads(context.Background(), &s3.ListMultipartUploadsInput{
			Bucket: aws.String(bucketName),
		})
		if uploads != nil {
			for _, u := range uploads.Uploads {
				_, _ = client.AbortMultipartUpload(context.Background(), &s3.AbortMultipartUploadInput{
					Bucket:   aws.String(bucketName),
					Key:      u.Key,
					UploadId: u.UploadId,
				})
			}
		}
		_, _ = client.DeleteBucket(context.Background(), &s3.DeleteBucketInput{
			Bucket: aws.String(bucketName),
		})
	})

	// Create two multipart uploads
	upload1, err := client.CreateMultipartUpload(ctx, &s3.CreateMultipartUploadInput{
		Bucket: aws.String(bucketName),
		Key:    aws.String(key1),
	})
	if err != nil {
		t.Fatal(err)
	}

	upload2, err := client.CreateMultipartUpload(ctx, &s3.CreateMultipartUploadInput{
		Bucket: aws.String(bucketName),
		Key:    aws.String(key2),
	})
	if err != nil {
		t.Fatal(err)
	}

	// List multipart uploads
	listResult, err := client.ListMultipartUploads(ctx, &s3.ListMultipartUploadsInput{
		Bucket: aws.String(bucketName),
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("UploadId", "NextUploadIdMarker", "Initiated", "ResultMetadata"),
		golden.WithIgnoreOrder(false)).Assert(t.Name(), listResult)

	// Cleanup
	_, _ = client.AbortMultipartUpload(context.Background(), &s3.AbortMultipartUploadInput{
		Bucket:   aws.String(bucketName),
		Key:      aws.String(key1),
		UploadId: upload1.UploadId,
	})
	_, _ = client.AbortMultipartUpload(context.Background(), &s3.AbortMultipartUploadInput{
		Bucket:   aws.String(bucketName),
		Key:      aws.String(key2),
		UploadId: upload2.UploadId,
	})
}

func TestS3_MultipartUpload_ListParts(t *testing.T) {
	client := newS3Client(t)
	ctx := t.Context()
	bucketName := "test-list-parts"
	key := "multipart-file.bin"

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

	// Upload two parts
	_, err = client.UploadPart(ctx, &s3.UploadPartInput{
		Bucket:     aws.String(bucketName),
		Key:        aws.String(key),
		UploadId:   uploadID,
		PartNumber: aws.Int32(1),
		Body:       strings.NewReader("part 1 content"),
	})
	if err != nil {
		t.Fatal(err)
	}

	_, err = client.UploadPart(ctx, &s3.UploadPartInput{
		Bucket:     aws.String(bucketName),
		Key:        aws.String(key),
		UploadId:   uploadID,
		PartNumber: aws.Int32(2),
		Body:       strings.NewReader("part 2 content"),
	})
	if err != nil {
		t.Fatal(err)
	}

	// List parts
	listResult, err := client.ListParts(ctx, &s3.ListPartsInput{
		Bucket:   aws.String(bucketName),
		Key:      aws.String(key),
		UploadId: uploadID,
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("UploadId", "ETag", "LastModified", "ResultMetadata"),
		golden.WithIgnoreOrder(false)).Assert(t.Name()+"_list", listResult)

	// Cleanup
	_, _ = client.AbortMultipartUpload(context.Background(), &s3.AbortMultipartUploadInput{
		Bucket:   aws.String(bucketName),
		Key:      aws.String(key),
		UploadId: uploadID,
	})
}

func TestS3_Versioning_ListObjectVersions(t *testing.T) {
	client := newS3Client(t)
	ctx := t.Context()
	bucketName := "test-versioning-list-versions"
	key := "test-list-versions-key.txt"

	// Create bucket
	_, err := client.CreateBucket(ctx, &s3.CreateBucketInput{
		Bucket: aws.String(bucketName),
	})
	if err != nil {
		t.Fatalf("failed to create bucket: %v", err)
	}

	t.Cleanup(func() {
		// List and delete all versions
		versions, _ := client.ListObjectVersions(context.Background(), &s3.ListObjectVersionsInput{
			Bucket: aws.String(bucketName),
		})
		if versions != nil {
			for _, v := range versions.Versions {
				_, _ = client.DeleteObject(context.Background(), &s3.DeleteObjectInput{
					Bucket:    aws.String(bucketName),
					Key:       v.Key,
					VersionId: v.VersionId,
				})
			}
			for _, dm := range versions.DeleteMarkers {
				_, _ = client.DeleteObject(context.Background(), &s3.DeleteObjectInput{
					Bucket:    aws.String(bucketName),
					Key:       dm.Key,
					VersionId: dm.VersionId,
				})
			}
		}
		_, _ = client.DeleteBucket(context.Background(), &s3.DeleteBucketInput{
			Bucket: aws.String(bucketName),
		})
	})

	// Enable versioning
	_, err = client.PutBucketVersioning(ctx, &s3.PutBucketVersioningInput{
		Bucket: aws.String(bucketName),
		VersioningConfiguration: &types.VersioningConfiguration{
			Status: types.BucketVersioningStatusEnabled,
		},
	})
	if err != nil {
		t.Fatalf("failed to enable versioning: %v", err)
	}

	// Put three versions
	for i := 1; i <= 3; i++ {
		_, err = client.PutObject(ctx, &s3.PutObjectInput{
			Bucket: aws.String(bucketName),
			Key:    aws.String(key),
			Body:   bytes.NewReader([]byte("version " + string(rune('0'+i)))),
		})
		if err != nil {
			t.Fatalf("failed to put object v%d: %v", i, err)
		}
	}

	// Delete object (creates delete marker)
	_, err = client.DeleteObject(context.Background(), &s3.DeleteObjectInput{
		Bucket: aws.String(bucketName),
		Key:    aws.String(key),
	})
	if err != nil {
		t.Fatalf("failed to delete object: %v", err)
	}

	// List object versions
	listResult, err := client.ListObjectVersions(ctx, &s3.ListObjectVersionsInput{
		Bucket: aws.String(bucketName),
	})
	if err != nil {
		t.Fatalf("failed to list object versions: %v", err)
	}

	// Should have 3 versions
	if len(listResult.Versions) != 3 {
		t.Errorf("expected 3 versions, got %d", len(listResult.Versions))
	}

	// Should have 1 delete marker
	if len(listResult.DeleteMarkers) != 1 {
		t.Errorf("expected 1 delete marker, got %d", len(listResult.DeleteMarkers))
	}

	// Check that only one version (the latest before delete) or delete marker is marked as latest
	latestCount := 0
	for _, v := range listResult.Versions {
		if v.IsLatest != nil && *v.IsLatest {
			latestCount++
		}
	}
	for _, dm := range listResult.DeleteMarkers {
		if dm.IsLatest != nil && *dm.IsLatest {
			latestCount++
		}
	}

	if latestCount != 1 {
		t.Errorf("expected exactly 1 latest version/marker, got %d", latestCount)
	}
}

func TestS3_DeleteObjects(t *testing.T) {
	client := newS3Client(t)
	ctx := t.Context()
	bucketName := "test-delete-objects-bucket"

	// Create bucket.
	_, err := client.CreateBucket(ctx, &s3.CreateBucketInput{
		Bucket: aws.String(bucketName),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteBucket(context.Background(), &s3.DeleteBucketInput{
			Bucket: aws.String(bucketName),
		})
	})

	// Put multiple objects.
	keys := []string{"obj1.txt", "obj2.txt", "obj3.txt"}
	for _, key := range keys {
		_, err := client.PutObject(ctx, &s3.PutObjectInput{
			Bucket: aws.String(bucketName),
			Key:    aws.String(key),
			Body:   strings.NewReader("content-" + key),
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	// Delete multiple objects.
	deleteOutput, err := client.DeleteObjects(ctx, &s3.DeleteObjectsInput{
		Bucket: aws.String(bucketName),
		Delete: &types.Delete{
			Objects: []types.ObjectIdentifier{
				{Key: aws.String("obj1.txt")},
				{Key: aws.String("obj2.txt")},
				{Key: aws.String("obj3.txt")},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("VersionId", "ResultMetadata")).Assert(t.Name(), deleteOutput)

	// Verify objects are deleted.
	listOutput, err := client.ListObjectsV2(ctx, &s3.ListObjectsV2Input{
		Bucket: aws.String(bucketName),
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(listOutput.Contents) != 0 {
		t.Errorf("expected 0 objects after delete, got %d", len(listOutput.Contents))
	}
}

func TestS3_CopyObject(t *testing.T) {
	client := newS3Client(t)
	ctx := t.Context()
	bucketName := "test-copy-object-bucket"

	// Create bucket.
	_, err := client.CreateBucket(ctx, &s3.CreateBucketInput{
		Bucket: aws.String(bucketName),
	})
	if err != nil {
		t.Fatal(err)
	}

	// Put source object.
	_, err = client.PutObject(ctx, &s3.PutObjectInput{
		Bucket: aws.String(bucketName),
		Key:    aws.String("source.txt"),
		Body:   bytes.NewReader([]byte("copy me")),
	})
	if err != nil {
		t.Fatal(err)
	}

	// Copy object within same bucket.
	copyOutput, err := client.CopyObject(ctx, &s3.CopyObjectInput{
		Bucket:     aws.String(bucketName),
		Key:        aws.String("dest.txt"),
		CopySource: aws.String(bucketName + "/source.txt"),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields(
		"ETag", "LastModified", "ResultMetadata",
		"CopySourceVersionId",
	)).Assert(t.Name(), copyOutput)
}

// TestS3_CopyObjectPreservesSSEKMS verifies that CopyObject applies the
// SSE-KMS settings from the copy request itself to the destination object,
// matching AWS's CopyObject SSE semantics.
func TestS3_CopyObjectPreservesSSEKMS(t *testing.T) {
	client := newS3Client(t)
	ctx := t.Context()
	bucketName := "test-copy-object-sse-bucket"

	_, err := client.CreateBucket(ctx, &s3.CreateBucketInput{
		Bucket: aws.String(bucketName),
	})
	if err != nil {
		t.Fatal(err)
	}

	_, err = client.PutObject(ctx, &s3.PutObjectInput{
		Bucket: aws.String(bucketName),
		Key:    aws.String("source.txt"),
		Body:   bytes.NewReader([]byte("copy me")),
	})
	if err != nil {
		t.Fatal(err)
	}

	_, err = client.CopyObject(ctx, &s3.CopyObjectInput{
		Bucket:               aws.String(bucketName),
		Key:                  aws.String("dest.txt"),
		CopySource:           aws.String(bucketName + "/source.txt"),
		ServerSideEncryption: types.ServerSideEncryptionAwsKms,
		SSEKMSKeyId:          aws.String("arn:aws:kms:us-east-1:000000000000:key/test-key"),
	})
	if err != nil {
		t.Fatal(err)
	}

	headOutput, err := client.HeadObject(ctx, &s3.HeadObjectInput{
		Bucket: aws.String(bucketName),
		Key:    aws.String("dest.txt"),
	})
	if err != nil {
		t.Fatal(err)
	}

	if headOutput.ServerSideEncryption != types.ServerSideEncryptionAwsKms {
		t.Errorf("expected persisted SSE algorithm aws:kms, got %s", headOutput.ServerSideEncryption)
	}

	if aws.ToString(headOutput.SSEKMSKeyId) == "" {
		t.Error("expected persisted SSEKMSKeyId to be set")
	}
}

// TestS3_CopyObject_URLEncodedSource verifies that the URL-encoded
// form of x-amz-copy-source is accepted, matching AWS S3 behavior.
// Some AWS Go SDK callers escape the entire "bucket/key" string with
// url.PathEscape to be safe with keys containing '/', '+', or spaces.
func TestS3_CopyObject_URLEncodedSource(t *testing.T) {
	client := newS3Client(t)
	ctx := t.Context()
	bucketName := "test-copy-encoded-source-bucket"

	_, err := client.CreateBucket(ctx, &s3.CreateBucketInput{
		Bucket: aws.String(bucketName),
	})
	if err != nil {
		t.Fatal(err)
	}

	_, err = client.PutObject(ctx, &s3.PutObjectInput{
		Bucket: aws.String(bucketName),
		Key:    aws.String("dir/source.txt"),
		Body:   bytes.NewReader([]byte("encoded copy")),
	})
	if err != nil {
		t.Fatal(err)
	}

	// url.PathEscape encodes '/' as %2F so the entire path becomes
	// percent-encoded — this is the form that previously failed.
	encoded := url.PathEscape(bucketName + "/dir/source.txt")

	_, err = client.CopyObject(ctx, &s3.CopyObjectInput{
		Bucket:     aws.String(bucketName),
		Key:        aws.String("dir/dest.txt"),
		CopySource: aws.String(encoded),
	})
	if err != nil {
		t.Fatalf("CopyObject with URL-encoded source should succeed: %v", err)
	}

	got, err := client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(bucketName),
		Key:    aws.String("dir/dest.txt"),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer got.Body.Close()

	body, err := io.ReadAll(got.Body)
	if err != nil {
		t.Fatal(err)
	}

	if string(body) != "encoded copy" {
		t.Errorf("unexpected body: got=%q want=%q", string(body), "encoded copy")
	}
}

func TestS3_PutAndGetObjectTagging(t *testing.T) {
	client := newS3Client(t)
	ctx := t.Context()
	bucket := "test-tagging-bucket"
	key := "test-object"

	// Create bucket.
	_, err := client.CreateBucket(ctx, &s3.CreateBucketInput{
		Bucket: aws.String(bucket),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteObject(context.Background(), &s3.DeleteObjectInput{
			Bucket: aws.String(bucket),
			Key:    aws.String(key),
		})
		_, _ = client.DeleteBucket(context.Background(), &s3.DeleteBucketInput{
			Bucket: aws.String(bucket),
		})
	})

	// Put object.
	_, err = client.PutObject(ctx, &s3.PutObjectInput{
		Bucket: aws.String(bucket),
		Key:    aws.String(key),
		Body:   strings.NewReader("original-body"),
	})
	if err != nil {
		t.Fatal(err)
	}

	// Put tags.
	_, err = client.PutObjectTagging(ctx, &s3.PutObjectTaggingInput{
		Bucket: aws.String(bucket),
		Key:    aws.String(key),
		Tagging: &types.Tagging{
			TagSet: []types.Tag{
				{Key: aws.String("env"), Value: aws.String("test")},
				{Key: aws.String("team"), Value: aws.String("platform")},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Get tags and verify sorted order via golden test.
	tagOutput, err := client.GetObjectTagging(ctx, &s3.GetObjectTaggingInput{
		Bucket: aws.String(bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name(), tagOutput.TagSet)

	// Verify body not overwritten.
	getOutput, err := client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		t.Fatal(err)
	}

	body, _ := io.ReadAll(getOutput.Body)
	if string(body) != "original-body" {
		t.Errorf("body = %q, want %q", string(body), "original-body")
	}
}

func TestS3_PutObject_KeyWithLeadingSlash(t *testing.T) {
	client := newS3Client(t)
	ctx := t.Context()
	bucket := "test-leading-slash-bucket"
	key := "/path/to/object.txt"

	_, err := client.CreateBucket(ctx, &s3.CreateBucketInput{
		Bucket: aws.String(bucket),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteObject(context.Background(), &s3.DeleteObjectInput{
			Bucket: aws.String(bucket),
			Key:    aws.String(key),
		})
		_, _ = client.DeleteBucket(context.Background(), &s3.DeleteBucketInput{
			Bucket: aws.String(bucket),
		})
	})

	// PutObject with a key that starts with "/" produces a double slash in
	// path-style URLs (e.g., /bucket//path/to/object.txt). Go's ServeMux
	// would return 301 for this without the path cleaning fix.
	_, err = client.PutObject(ctx, &s3.PutObjectInput{
		Bucket: aws.String(bucket),
		Key:    aws.String(key),
		Body:   strings.NewReader("hello"),
	})
	if err != nil {
		t.Fatalf("PutObject with leading slash key failed: %v", err)
	}

	getOutput, err := client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		t.Fatalf("GetObject with leading slash key failed: %v", err)
	}

	gotBody, _ := io.ReadAll(getOutput.Body)
	if string(gotBody) != "hello" {
		t.Errorf("body = %q, want %q", string(gotBody), "hello")
	}
}

// TestS3_KeysWithPathSegmentsStayDistinct verifies that keys which differ
// only by empty, "." or ".." segments, a leading slash or a trailing slash
// are stored, listed, read, copied and deleted as distinct objects.
func TestS3_KeysWithPathSegmentsStayDistinct(t *testing.T) {
	client := newS3Client(t)
	ctx := t.Context()
	bucket := "test-path-segment-keys"
	keys := []string{"plain", "a/b", "dir/", "/lead", "a//b", "a/./b", "a/../b"}
	copyKey := "copy//of/./a//b"

	if _, err := client.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: aws.String(bucket)}); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		for _, key := range append(keys, copyKey) {
			_, _ = client.DeleteObject(context.Background(), &s3.DeleteObjectInput{Bucket: aws.String(bucket), Key: aws.String(key)})
		}

		_, _ = client.DeleteBucket(context.Background(), &s3.DeleteBucketInput{Bucket: aws.String(bucket)})
	})

	for _, key := range keys {
		if _, err := client.PutObject(ctx, &s3.PutObjectInput{
			Bucket: aws.String(bucket),
			Key:    aws.String(key),
			Body:   strings.NewReader("body of " + key),
		}); err != nil {
			t.Fatalf("PutObject(%q): %v", key, err)
		}
	}

	listed, err := client.ListObjectsV2(ctx, &s3.ListObjectsV2Input{Bucket: aws.String(bucket)})
	if err != nil {
		t.Fatal(err)
	}

	gotKeys := make([]string, 0, len(listed.Contents))
	for _, obj := range listed.Contents {
		gotKeys = append(gotKeys, aws.ToString(obj.Key))
	}

	wantKeys := slices.Clone(keys)
	slices.Sort(wantKeys)

	if !slices.Equal(gotKeys, wantKeys) {
		t.Fatalf("listed keys = %q, want %q", gotKeys, wantKeys)
	}

	for _, key := range keys {
		want := "body of " + key

		got, err := client.GetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(bucket), Key: aws.String(key)})
		if err != nil {
			t.Fatalf("GetObject(%q): %v", key, err)
		}

		body, _ := io.ReadAll(got.Body)
		_ = got.Body.Close()

		if string(body) != want {
			t.Errorf("GetObject(%q) body = %q, want %q", key, body, want)
		}

		head, err := client.HeadObject(ctx, &s3.HeadObjectInput{Bucket: aws.String(bucket), Key: aws.String(key)})
		if err != nil {
			t.Fatalf("HeadObject(%q): %v", key, err)
		}

		if aws.ToInt64(head.ContentLength) != int64(len(want)) {
			t.Errorf("HeadObject(%q) ContentLength = %d, want %d", key, aws.ToInt64(head.ContentLength), len(want))
		}
	}

	if _, err := client.CopyObject(ctx, &s3.CopyObjectInput{
		Bucket:     aws.String(bucket),
		Key:        aws.String(copyKey),
		CopySource: aws.String(bucket + "/a//b"),
	}); err != nil {
		t.Fatalf("CopyObject: %v", err)
	}

	copied, err := client.GetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(bucket), Key: aws.String(copyKey)})
	if err != nil {
		t.Fatalf("GetObject(%q): %v", copyKey, err)
	}

	copiedBody, _ := io.ReadAll(copied.Body)
	_ = copied.Body.Close()

	if string(copiedBody) != "body of a//b" {
		t.Errorf("copied body = %q, want %q", copiedBody, "body of a//b")
	}

	for _, key := range append(keys, copyKey) {
		if _, err := client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: aws.String(bucket), Key: aws.String(key)}); err != nil {
			t.Fatalf("DeleteObject(%q): %v", key, err)
		}
	}

	remaining, err := client.ListObjectsV2(ctx, &s3.ListObjectsV2Input{Bucket: aws.String(bucket)})
	if err != nil {
		t.Fatal(err)
	}

	if len(remaining.Contents) != 0 {
		t.Errorf("objects left after delete: %d", len(remaining.Contents))
	}
}

// TestS3_KeysWithEncodedCharactersStayDistinct verifies that keys holding
// unicode, spaces, plus signs, percent signs and repeated slashes are stored,
// listed, read and deleted under exactly the key sent, so "a b", "a+b" and
// "a%20b" are three different objects.
func TestS3_KeysWithEncodedCharactersStayDistinct(t *testing.T) {
	client := newS3Client(t)
	ctx := t.Context()
	bucket := "test-encoded-character-keys"
	keys := []string{
		"a b", "a+b", "a%20b", "a%2Fb", "100%", "what?",
		"日本語/ключ", "🐧", "my dir//a b+c", "ünï/ /+/ ",
	}

	if _, err := client.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: aws.String(bucket)}); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		for _, key := range keys {
			_, _ = client.DeleteObject(context.Background(), &s3.DeleteObjectInput{Bucket: aws.String(bucket), Key: aws.String(key)})
		}

		_, _ = client.DeleteBucket(context.Background(), &s3.DeleteBucketInput{Bucket: aws.String(bucket)})
	})

	for _, key := range keys {
		if _, err := client.PutObject(ctx, &s3.PutObjectInput{
			Bucket: aws.String(bucket),
			Key:    aws.String(key),
			Body:   strings.NewReader("body of " + key),
		}); err != nil {
			t.Fatalf("PutObject(%q): %v", key, err)
		}
	}

	listed, err := client.ListObjectsV2(ctx, &s3.ListObjectsV2Input{Bucket: aws.String(bucket)})
	if err != nil {
		t.Fatal(err)
	}

	gotKeys := make([]string, 0, len(listed.Contents))
	for _, obj := range listed.Contents {
		gotKeys = append(gotKeys, aws.ToString(obj.Key))
	}

	wantKeys := slices.Clone(keys)
	slices.Sort(wantKeys)

	if !slices.Equal(gotKeys, wantKeys) {
		t.Fatalf("listed keys = %q, want %q", gotKeys, wantKeys)
	}

	for _, key := range keys {
		got, err := client.GetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(bucket), Key: aws.String(key)})
		if err != nil {
			t.Fatalf("GetObject(%q): %v", key, err)
		}

		body, _ := io.ReadAll(got.Body)
		_ = got.Body.Close()

		if want := "body of " + key; string(body) != want {
			t.Errorf("GetObject(%q) body = %q, want %q", key, body, want)
		}
	}

	for _, key := range keys {
		if _, err := client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: aws.String(bucket), Key: aws.String(key)}); err != nil {
			t.Fatalf("DeleteObject(%q): %v", key, err)
		}
	}

	remaining, err := client.ListObjectsV2(ctx, &s3.ListObjectsV2Input{Bucket: aws.String(bucket)})
	if err != nil {
		t.Fatal(err)
	}

	if len(remaining.Contents) != 0 {
		t.Errorf("objects left after delete: %d", len(remaining.Contents))
	}
}

// TestS3_DotSegmentsOutOfAnotherPrefixUseCleanedPath verifies that a path
// starting under another service's prefix whose ".." segments resolve to an
// S3 object is still served from the cleaned path.
func TestS3_DotSegmentsOutOfAnotherPrefixUseCleanedPath(t *testing.T) {
	client := newS3Client(t)
	ctx := t.Context()
	bucket := "test-dot-segments-prefix"

	if _, err := client.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: aws.String(bucket)}); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteObject(context.Background(), &s3.DeleteObjectInput{Bucket: aws.String(bucket), Key: aws.String("key")})
		_, _ = client.DeleteBucket(context.Background(), &s3.DeleteBucketInput{Bucket: aws.String(bucket)})
	})

	if _, err := client.PutObject(ctx, &s3.PutObjectInput{
		Bucket: aws.String(bucket),
		Key:    aws.String("key"),
		Body:   strings.NewReader("real-object"),
	}); err != nil {
		t.Fatal(err)
	}

	for _, p := range []string{
		"/kumo/cdn/E123/../../../" + bucket + "/key",
		"/2020-05-31/distribution/../../" + bucket + "/key",
	} {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, kumoEndpoint+p, http.NoBody)
		if err != nil {
			t.Fatal(err)
		}

		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("GET %s: %v", p, err)
		}

		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()

		if resp.StatusCode != http.StatusOK || string(body) != "real-object" {
			t.Errorf("GET %s = %d %q, want 200 %q", p, resp.StatusCode, body, "real-object")
		}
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

	if _, err := client.GetPublicAccessBlock(ctx, &s3.GetPublicAccessBlockInput{
		Bucket: aws.String(bucket),
	}); err == nil {
		t.Fatal("expected NoSuchPublicAccessBlockConfiguration after delete, got nil")
	}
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
	if err == nil {
		t.Fatal("expected NoSuchCORSConfiguration error")
	}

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
}

func TestS3_PutObjectWithTagging(t *testing.T) {
	client := newS3Client(t)
	ctx := t.Context()
	bucket := "test-put-object-tagging"
	key := "tagged-object.txt"

	_, err := client.CreateBucket(ctx, &s3.CreateBucketInput{
		Bucket: aws.String(bucket),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteObject(context.Background(), &s3.DeleteObjectInput{Bucket: aws.String(bucket), Key: aws.String(key)})
		_, _ = client.DeleteBucket(context.Background(), &s3.DeleteBucketInput{Bucket: aws.String(bucket)})
	})

	_, err = client.PutObject(ctx, &s3.PutObjectInput{
		Bucket:  aws.String(bucket),
		Key:     aws.String(key),
		Body:    strings.NewReader("hello"),
		Tagging: aws.String("env=test&team=infra"),
	})
	if err != nil {
		t.Fatal(err)
	}

	tagOutput, err := client.GetObjectTagging(ctx, &s3.GetObjectTaggingInput{
		Bucket: aws.String(bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name(), tagOutput)
}

func TestS3_PutObjectWithSSEKMS(t *testing.T) {
	client := newS3Client(t)
	ctx := t.Context()
	bucket := "test-put-object-sse"
	key := "encrypted.txt"

	_, err := client.CreateBucket(ctx, &s3.CreateBucketInput{
		Bucket: aws.String(bucket),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteObject(context.Background(), &s3.DeleteObjectInput{Bucket: aws.String(bucket), Key: aws.String(key)})
		_, _ = client.DeleteBucket(context.Background(), &s3.DeleteBucketInput{Bucket: aws.String(bucket)})
	})

	_, err = client.PutObject(ctx, &s3.PutObjectInput{
		Bucket:               aws.String(bucket),
		Key:                  aws.String(key),
		Body:                 strings.NewReader("secret"),
		ServerSideEncryption: types.ServerSideEncryptionAwsKms,
		SSEKMSKeyId:          aws.String("arn:aws:kms:us-east-1:000000000000:key/test-key"),
	})
	if err != nil {
		t.Fatal(err)
	}

	headOutput, err := client.HeadObject(ctx, &s3.HeadObjectInput{
		Bucket: aws.String(bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		t.Fatal(err)
	}

	if headOutput.ServerSideEncryption != types.ServerSideEncryptionAwsKms {
		t.Errorf("expected SSE algorithm aws:kms, got %s", headOutput.ServerSideEncryption)
	}

	if aws.ToString(headOutput.SSEKMSKeyId) == "" {
		t.Error("expected SSEKMSKeyId to be set")
	}
}

// TestS3_PutObjectFallsBackToBucketDefaultEncryption verifies that, absent
// SSE headers on the request, PutObject applies the destination bucket's
// default encryption, matching AWS's PutObject semantics.
func TestS3_PutObjectFallsBackToBucketDefaultEncryption(t *testing.T) {
	client := newS3Client(t)
	ctx := t.Context()
	bucket := "test-put-object-bucket-default-sse"
	key := "encrypted.txt"

	_, err := client.CreateBucket(ctx, &s3.CreateBucketInput{
		Bucket: aws.String(bucket),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteObject(context.Background(), &s3.DeleteObjectInput{Bucket: aws.String(bucket), Key: aws.String(key)})
		_, _ = client.DeleteBucket(context.Background(), &s3.DeleteBucketInput{Bucket: aws.String(bucket)})
	})

	if _, err := client.PutBucketEncryption(ctx, &s3.PutBucketEncryptionInput{
		Bucket: aws.String(bucket),
		ServerSideEncryptionConfiguration: &types.ServerSideEncryptionConfiguration{
			Rules: []types.ServerSideEncryptionRule{
				{
					ApplyServerSideEncryptionByDefault: &types.ServerSideEncryptionByDefault{
						SSEAlgorithm:   types.ServerSideEncryptionAwsKms,
						KMSMasterKeyID: aws.String("bucket-default-key"),
					},
				},
			},
		},
	}); err != nil {
		t.Fatalf("failed to put bucket encryption: %v", err)
	}

	_, err = client.PutObject(ctx, &s3.PutObjectInput{
		Bucket: aws.String(bucket),
		Key:    aws.String(key),
		Body:   strings.NewReader("secret"),
	})
	if err != nil {
		t.Fatal(err)
	}

	headOutput, err := client.HeadObject(ctx, &s3.HeadObjectInput{
		Bucket: aws.String(bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		t.Fatal(err)
	}

	if headOutput.ServerSideEncryption != types.ServerSideEncryptionAwsKms {
		t.Errorf("expected SSE algorithm aws:kms, got %s", headOutput.ServerSideEncryption)
	}

	if aws.ToString(headOutput.SSEKMSKeyId) == "" {
		t.Error("expected SSEKMSKeyId to be set")
	}
}

// TestS3_PutObjectRequestSSEHeadersWinOverBucketDefault verifies that
// explicit SSE headers on a PutObject request take precedence over the
// destination bucket's default encryption, matching AWS's PutObject
// semantics.
func TestS3_PutObjectRequestSSEHeadersWinOverBucketDefault(t *testing.T) {
	client := newS3Client(t)
	ctx := t.Context()
	bucket := "test-put-object-sse-request-wins"
	key := "encrypted.txt"

	_, err := client.CreateBucket(ctx, &s3.CreateBucketInput{
		Bucket: aws.String(bucket),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteObject(context.Background(), &s3.DeleteObjectInput{Bucket: aws.String(bucket), Key: aws.String(key)})
		_, _ = client.DeleteBucket(context.Background(), &s3.DeleteBucketInput{Bucket: aws.String(bucket)})
	})

	if _, err := client.PutBucketEncryption(ctx, &s3.PutBucketEncryptionInput{
		Bucket: aws.String(bucket),
		ServerSideEncryptionConfiguration: &types.ServerSideEncryptionConfiguration{
			Rules: []types.ServerSideEncryptionRule{
				{
					ApplyServerSideEncryptionByDefault: &types.ServerSideEncryptionByDefault{
						SSEAlgorithm:   types.ServerSideEncryptionAwsKms,
						KMSMasterKeyID: aws.String("bucket-default-key"),
					},
				},
			},
		},
	}); err != nil {
		t.Fatalf("failed to put bucket encryption: %v", err)
	}

	_, err = client.PutObject(ctx, &s3.PutObjectInput{
		Bucket:               aws.String(bucket),
		Key:                  aws.String(key),
		Body:                 strings.NewReader("secret"),
		ServerSideEncryption: types.ServerSideEncryptionAwsKms,
		SSEKMSKeyId:          aws.String("request-key"),
	})
	if err != nil {
		t.Fatal(err)
	}

	headOutput, err := client.HeadObject(ctx, &s3.HeadObjectInput{
		Bucket: aws.String(bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		t.Fatal(err)
	}

	if aws.ToString(headOutput.SSEKMSKeyId) != "request-key" {
		t.Errorf("SSEKMSKeyId: got %q, want %q", aws.ToString(headOutput.SSEKMSKeyId), "request-key")
	}
}

// postPresignedForm builds a multipart/form-data body from the presigned POST
// fields plus the object content (the file field is written last, as AWS
// requires) and sends it to the presigned URL.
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

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("failed to POST form: %v", err)
	}

	return resp
}

func TestS3_PresignedPost_PutObject(t *testing.T) {
	client := newS3Client(t)
	presignClient := newS3PresignClient(t)
	ctx := t.Context()
	bucketName := "test-presigned-post-object"
	key := "test-presigned-post-key.txt"
	content := []byte("Hello, presigned POST!")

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

	presigned, err := presignClient.PresignPostObject(ctx, &s3.PutObjectInput{
		Bucket: aws.String(bucketName),
		Key:    aws.String(key),
	}, func(opts *s3.PresignPostOptions) {
		opts.Expires = 15 * time.Minute
	})
	if err != nil {
		t.Fatalf("failed to presign POST: %v", err)
	}

	resp := postPresignedForm(t, presigned, content, nil)
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusNoContent {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("expected status 204, got %d: %s", resp.StatusCode, b)
	}

	result, err := client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(bucketName),
		Key:    aws.String(key),
	})
	if err != nil {
		t.Fatalf("failed to get object: %v", err)
	}
	defer result.Body.Close()

	body, err := io.ReadAll(result.Body)
	if err != nil {
		t.Fatalf("failed to read body: %v", err)
	}

	if !bytes.Equal(body, content) {
		t.Errorf("expected content %q, got %q", content, body)
	}
}

func TestS3_PresignedPost_SuccessActionStatus201(t *testing.T) {
	client := newS3Client(t)
	presignClient := newS3PresignClient(t)
	ctx := t.Context()
	bucketName := "test-presigned-post-201"
	key := "test-presigned-post-201-key.txt"
	content := []byte("Hello, POST 201!")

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

	presigned, err := presignClient.PresignPostObject(ctx, &s3.PutObjectInput{
		Bucket: aws.String(bucketName),
		Key:    aws.String(key),
	}, func(opts *s3.PresignPostOptions) {
		opts.Expires = 15 * time.Minute
		// Every submitted field must be covered by a policy condition.
		opts.Conditions = []any{map[string]string{"success_action_status": "201"}}
	})
	if err != nil {
		t.Fatalf("failed to presign POST: %v", err)
	}

	resp := postPresignedForm(t, presigned, content, map[string]string{
		"success_action_status": "201",
	})
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusCreated {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("expected status 201, got %d: %s", resp.StatusCode, b)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("failed to read response body: %v", err)
	}

	var postResp struct {
		XMLName xml.Name `xml:"PostResponse"`
		Bucket  string   `xml:"Bucket"`
		Key     string   `xml:"Key"`
		ETag    string   `xml:"ETag"`
	}

	if err := xml.Unmarshal(body, &postResp); err != nil {
		t.Fatalf("failed to unmarshal PostResponse: %v (body: %s)", err, body)
	}

	if postResp.Bucket != bucketName {
		t.Errorf("expected bucket %q, got %q", bucketName, postResp.Bucket)
	}

	if postResp.Key != key {
		t.Errorf("expected key %q, got %q", key, postResp.Key)
	}

	if postResp.ETag == "" {
		t.Error("expected non-empty ETag in PostResponse")
	}
}

func TestS3_DeleteObjectTagging(t *testing.T) {
	client := newS3Client(t)
	ctx := t.Context()
	bucket := "test-delete-object-tagging"
	key := "tagged-object"

	if _, err := client.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: aws.String(bucket)}); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteObject(context.Background(), &s3.DeleteObjectInput{Bucket: aws.String(bucket), Key: aws.String(key)})
		_, _ = client.DeleteBucket(context.Background(), &s3.DeleteBucketInput{Bucket: aws.String(bucket)})
	})

	if _, err := client.PutObject(ctx, &s3.PutObjectInput{
		Bucket: aws.String(bucket),
		Key:    aws.String(key),
		Body:   strings.NewReader("keep-me"),
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := client.PutObjectTagging(ctx, &s3.PutObjectTaggingInput{
		Bucket: aws.String(bucket),
		Key:    aws.String(key),
		Tagging: &types.Tagging{TagSet: []types.Tag{
			{Key: aws.String("env"), Value: aws.String("test")},
		}},
	}); err != nil {
		t.Fatal(err)
	}

	delOut, err := client.DeleteObjectTagging(ctx, &s3.DeleteObjectTaggingInput{
		Bucket: aws.String(bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		t.Fatalf("DeleteObjectTagging: %v", err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_delete", delOut)

	// The tag set is gone.
	tagOut, err := client.GetObjectTagging(ctx, &s3.GetObjectTaggingInput{Bucket: aws.String(bucket), Key: aws.String(key)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_tags", tagOut.TagSet)

	// The object itself survives.
	if _, err := client.HeadObject(ctx, &s3.HeadObjectInput{Bucket: aws.String(bucket), Key: aws.String(key)}); err != nil {
		t.Fatalf("HeadObject after DeleteObjectTagging: %v", err)
	}

	getOut, err := client.GetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(bucket), Key: aws.String(key)})
	if err != nil {
		t.Fatalf("GetObject after DeleteObjectTagging: %v", err)
	}

	body, _ := io.ReadAll(getOut.Body)
	if string(body) != "keep-me" {
		t.Errorf("body = %q, want %q", string(body), "keep-me")
	}

	// Deleting an empty tag set is idempotent.
	if _, err := client.DeleteObjectTagging(ctx, &s3.DeleteObjectTaggingInput{Bucket: aws.String(bucket), Key: aws.String(key)}); err != nil {
		t.Errorf("second DeleteObjectTagging: %v", err)
	}
}

func TestS3_DeleteObjectTagging_Errors(t *testing.T) {
	client := newS3Client(t)
	ctx := t.Context()
	bucket := "test-delete-object-tagging-errors"

	if _, err := client.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: aws.String(bucket)}); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteBucket(context.Background(), &s3.DeleteBucketInput{Bucket: aws.String(bucket)})
	})

	_, err := client.DeleteObjectTagging(ctx, &s3.DeleteObjectTaggingInput{Bucket: aws.String(bucket), Key: aws.String("missing")})
	assertS3ErrorCode(t, err, "NoSuchKey")

	_, err = client.DeleteObjectTagging(ctx, &s3.DeleteObjectTaggingInput{Bucket: aws.String("test-delete-object-tagging-no-bucket"), Key: aws.String("k")})
	assertS3ErrorCode(t, err, "NoSuchBucket")
}

func TestS3_DeleteBucketCors(t *testing.T) {
	client := newS3Client(t)
	ctx := t.Context()
	bucket := "test-delete-bucket-cors"

	if _, err := client.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: aws.String(bucket)}); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteBucket(context.Background(), &s3.DeleteBucketInput{Bucket: aws.String(bucket)})
	})

	if _, err := client.PutBucketCors(ctx, &s3.PutBucketCorsInput{
		Bucket: aws.String(bucket),
		CORSConfiguration: &types.CORSConfiguration{CORSRules: []types.CORSRule{{
			AllowedMethods: []string{"GET"},
			AllowedOrigins: []string{"https://example.com"},
		}}},
	}); err != nil {
		t.Fatal(err)
	}

	delOut, err := client.DeleteBucketCors(ctx, &s3.DeleteBucketCorsInput{Bucket: aws.String(bucket)})
	if err != nil {
		t.Fatalf("DeleteBucketCors: %v", err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_delete", delOut)

	_, err = client.GetBucketCors(ctx, &s3.GetBucketCorsInput{Bucket: aws.String(bucket)})
	assertS3ErrorCode(t, err, "NoSuchCORSConfiguration")

	// The bucket itself survives.
	if _, err := client.HeadBucket(ctx, &s3.HeadBucketInput{Bucket: aws.String(bucket)}); err != nil {
		t.Fatalf("HeadBucket after DeleteBucketCors: %v", err)
	}

	// Deleting an absent CORS configuration is idempotent.
	if _, err := client.DeleteBucketCors(ctx, &s3.DeleteBucketCorsInput{Bucket: aws.String(bucket)}); err != nil {
		t.Errorf("second DeleteBucketCors: %v", err)
	}

	_, err = client.DeleteBucketCors(ctx, &s3.DeleteBucketCorsInput{Bucket: aws.String("test-delete-bucket-cors-no-bucket")})
	assertS3ErrorCode(t, err, "NoSuchBucket")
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
	putOut, err := client.PutBucketAcl(ctx, &s3.PutBucketAclInput{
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
	})
	if err != nil {
		t.Fatalf("PutBucketAcl: %v", err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_put", putOut)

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

	// PutBucketAcl on an existing bucket must not be treated as CreateBucket.
	if _, err := client.HeadBucket(ctx, &s3.HeadBucketInput{Bucket: aws.String(bucket)}); err != nil {
		t.Fatalf("HeadBucket after PutBucketAcl: %v", err)
	}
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
