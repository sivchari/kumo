//go:build integration

package integration

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/sivchari/golden"
)

const systemMetadataBody = "hello"

// systemMetadataExpires is the Expires header the objects are stored with.
var systemMetadataExpires = time.Date(2030, time.January, 1, 0, 0, 0, 0, time.UTC)

// systemMetadataPut sets every system-defined metadata a client can set on an upload.
func systemMetadataPut(bucket, key string) *s3.PutObjectInput {
	return &s3.PutObjectInput{
		Bucket:                  aws.String(bucket),
		Key:                     aws.String(key),
		Body:                    strings.NewReader(systemMetadataBody),
		CacheControl:            aws.String("max-age=3600"),
		ContentDisposition:      aws.String(`attachment; filename="report.txt"`),
		ContentEncoding:         aws.String("gzip"),
		ContentLanguage:         aws.String("ja"),
		ContentType:             aws.String("text/plain"),
		Expires:                 aws.Time(systemMetadataExpires),
		WebsiteRedirectLocation: aws.String("/index.html"),
		StorageClass:            types.StorageClassStandardIa,
	}
}

// newSystemMetadataBucket creates a bucket that is emptied and deleted after the test.
func newSystemMetadataBucket(t *testing.T, client *s3.Client, name string) string {
	t.Helper()

	if _, err := client.CreateBucket(t.Context(), &s3.CreateBucketInput{Bucket: aws.String(name)}); err != nil {
		t.Fatalf("failed to create bucket: %v", err)
	}

	t.Cleanup(func() {
		ctx := context.Background()

		if listed, err := client.ListObjectsV2(ctx, &s3.ListObjectsV2Input{Bucket: aws.String(name)}); err == nil {
			for _, object := range listed.Contents {
				_, _ = client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: aws.String(name), Key: object.Key})
			}
		}

		_, _ = client.DeleteBucket(ctx, &s3.DeleteBucketInput{Bucket: aws.String(name)})
	})

	return name
}

// assertHeadObject asserts what HeadObject reports of a key against the golden file of name.
func assertHeadObject(t *testing.T, client *s3.Client, name, bucket, key string) {
	t.Helper()

	head, err := client.HeadObject(t.Context(), &s3.HeadObjectInput{Bucket: aws.String(bucket), Key: aws.String(key)})
	if err != nil {
		t.Fatalf("failed to head %s: %v", key, err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata", "LastModified")).Assert(name, head)
}

// Every way of reading an object reports what it was stored with, and a
// response-* parameter wins over the stored value.
func TestS3_SystemMetadata_PutObject(t *testing.T) {
	client := newS3Client(t)
	ctx := t.Context()
	bucket := newSystemMetadataBucket(t, client, "test-system-metadata-put")
	key := "report.txt"
	g := golden.New(t, golden.WithIgnoreFields("ResultMetadata", "LastModified", "Body"))

	put := systemMetadataPut(bucket, key)
	put.Metadata = map[string]string{"owner": "eric"}

	if _, err := client.PutObject(ctx, put); err != nil {
		t.Fatalf("failed to put object: %v", err)
	}

	got, err := client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(bucket), Key: aws.String(key), ResponseCacheControl: aws.String("no-store"),
		ResponseContentDisposition: aws.String("inline"),
	})
	if err != nil {
		t.Fatalf("failed to get object: %v", err)
	}

	defer got.Body.Close()

	g.Assert(t.Name()+"_get", got)

	ranged, err := client.GetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(bucket), Key: aws.String(key), Range: aws.String("bytes=0-1")})
	if err != nil {
		t.Fatalf("failed to get a range: %v", err)
	}

	defer ranged.Body.Close()

	g.Assert(t.Name()+"_get_range", ranged)

	head, err := client.HeadObject(ctx, &s3.HeadObjectInput{
		Bucket: aws.String(bucket), Key: aws.String(key), ResponseContentType: aws.String("application/json"),
	})
	if err != nil {
		t.Fatalf("failed to head object: %v", err)
	}

	g.Assert(t.Name()+"_head", head)

	_, err = client.GetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(bucket), Key: aws.String(key), IfNoneMatch: got.ETag})

	var notModified *awshttp.ResponseError
	if !errors.As(err, &notModified) {
		t.Fatalf("conditional GetObject error = %v, want a response error", err)
	}

	g.Assert(t.Name()+"_not_modified", map[string]any{
		"status":       notModified.HTTPStatusCode(),
		"cacheControl": notModified.Response.Header.Get("Cache-Control"),
		"expires":      notModified.Response.Header.Get("Expires"),
	})

	v1, err := client.ListObjects(ctx, &s3.ListObjectsInput{Bucket: aws.String(bucket)})
	if err != nil {
		t.Fatalf("failed to list objects: %v", err)
	}

	v2, err := client.ListObjectsV2(ctx, &s3.ListObjectsV2Input{Bucket: aws.String(bucket)})
	if err != nil {
		t.Fatalf("failed to list objects: %v", err)
	}

	versions, err := client.ListObjectVersions(ctx, &s3.ListObjectVersionsInput{Bucket: aws.String(bucket)})
	if err != nil {
		t.Fatalf("failed to list object versions: %v", err)
	}

	g.Assert(t.Name()+"_listed_classes", map[string]any{
		"ListObjects":        v1.Contents[0].StorageClass,
		"ListObjectsV2":      v2.Contents[0].StorageClass,
		"ListObjectVersions": versions.Versions[0].StorageClass,
	})
}

// The COPY directive keeps what the source was stored with, except the redirect
// location and the storage class, which only the request sets.
func TestS3_SystemMetadata_CopyObject(t *testing.T) {
	client := newS3Client(t)
	ctx := t.Context()
	bucket := newSystemMetadataBucket(t, client, "test-system-metadata-copy")
	source, copied := "source.txt", "copy.txt"

	if _, err := client.PutObject(ctx, systemMetadataPut(bucket, source)); err != nil {
		t.Fatalf("failed to put object: %v", err)
	}

	_, err := client.CopyObject(ctx, &s3.CopyObjectInput{
		Bucket:       aws.String(bucket),
		Key:          aws.String(copied),
		CopySource:   aws.String(bucket + "/" + source),
		StorageClass: types.StorageClassOnezoneIa,
	})
	if err != nil {
		t.Fatalf("failed to copy object: %v", err)
	}

	assertHeadObject(t, client, t.Name()+"_head", bucket, copied)
}

func TestS3_SystemMetadata_MultipartUpload(t *testing.T) {
	client := newS3Client(t)
	ctx := t.Context()
	bucket := newSystemMetadataBucket(t, client, "test-system-metadata-multipart")
	key := "parts.txt"
	put := systemMetadataPut(bucket, key)

	created, err := client.CreateMultipartUpload(ctx, &s3.CreateMultipartUploadInput{
		Bucket:                  put.Bucket,
		Key:                     put.Key,
		CacheControl:            put.CacheControl,
		ContentDisposition:      put.ContentDisposition,
		ContentEncoding:         put.ContentEncoding,
		ContentLanguage:         put.ContentLanguage,
		ContentType:             put.ContentType,
		Expires:                 put.Expires,
		WebsiteRedirectLocation: put.WebsiteRedirectLocation,
		StorageClass:            put.StorageClass,
	})
	if err != nil {
		t.Fatalf("failed to create multipart upload: %v", err)
	}

	uploads, err := client.ListMultipartUploads(ctx, &s3.ListMultipartUploadsInput{Bucket: aws.String(bucket)})
	if err != nil {
		t.Fatalf("failed to list multipart uploads: %v", err)
	}

	golden.New(t).Assert(t.Name()+"_listed_class", uploads.Uploads[0].StorageClass)

	part, err := client.UploadPart(ctx, &s3.UploadPartInput{
		Bucket:     aws.String(bucket),
		Key:        aws.String(key),
		UploadId:   created.UploadId,
		PartNumber: aws.Int32(1),
		Body:       put.Body,
	})
	if err != nil {
		t.Fatalf("failed to upload part: %v", err)
	}

	_, err = client.CompleteMultipartUpload(ctx, &s3.CompleteMultipartUploadInput{
		Bucket:   aws.String(bucket),
		Key:      aws.String(key),
		UploadId: created.UploadId,
		MultipartUpload: &types.CompletedMultipartUpload{
			Parts: []types.CompletedPart{{ETag: part.ETag, PartNumber: aws.Int32(1)}},
		},
	})
	if err != nil {
		t.Fatalf("failed to complete multipart upload: %v", err)
	}

	assertHeadObject(t, client, t.Name()+"_head", bucket, key)
}

func TestS3_SystemMetadata_PostForm(t *testing.T) {
	client := newS3Client(t)
	bucket := newSystemMetadataBucket(t, client, "test-system-metadata-post")
	key := "form.txt"
	// Field names are matched without regard to case.
	fields := map[string]string{
		"Cache-Control":                   "max-age=60",
		"content-disposition":             "inline",
		"Content-Encoding":                "gzip, aws-chunked",
		"Content-Language":                "en",
		"content-type":                    "text/csv",
		"Expires":                         "Tue, 01 Jan 2030 00:00:00 GMT",
		"x-amz-website-redirect-location": "/form.html",
		"x-amz-storage-class":             "GLACIER_IR",
	}

	conditions := make([]any, 0, len(fields))
	for name, value := range fields {
		conditions = append(conditions, map[string]string{name: value})
	}

	resp := postPresignedForm(t, presignPost(t, bucket, key, conditions...), []byte(systemMetadataBody), fields)
	defer resp.Body.Close()

	if resp.StatusCode/100 != 2 {
		t.Fatalf("POST returned %s", resp.Status)
	}

	assertHeadObject(t, client, t.Name()+"_head", bucket, key)
}

func TestS3_SystemMetadata_Refused(t *testing.T) {
	client := newS3Client(t)
	ctx := t.Context()
	bucket := newSystemMetadataBucket(t, client, "test-system-metadata-refused")
	g := golden.New(t)

	for name, input := range map[string]*s3.PutObjectInput{
		"class":    {StorageClass: types.StorageClass("COLD")},
		"redirect": {WebsiteRedirectLocation: aws.String("index.html")},
	} {
		input.Bucket, input.Key = aws.String(bucket), aws.String(name)

		_, err := client.PutObject(ctx, input)

		var respErr *awshttp.ResponseError
		if !errors.As(err, &respErr) {
			t.Fatalf("PutObject error = %v, want a response error", err)
		}

		refusal := apiErrorOf(t, err)
		refusal["Status"] = respErr.Response.Status
		g.Assert(t.Name()+"_"+name, refusal)
	}

	// CreateMultipartUpload and CopyObject read the storage class on paths of
	// their own.
	_, err := client.CreateMultipartUpload(ctx, &s3.CreateMultipartUploadInput{
		Bucket: aws.String(bucket), Key: aws.String("parts"), StorageClass: types.StorageClass("COLD"),
	})
	g.Assert(t.Name()+"_multipart_class", apiErrorOf(t, err))

	if _, err := client.PutObject(ctx, &s3.PutObjectInput{Bucket: aws.String(bucket), Key: aws.String("source")}); err != nil {
		t.Fatalf("failed to put object: %v", err)
	}

	_, err = client.CopyObject(ctx, &s3.CopyObjectInput{
		Bucket:       aws.String(bucket),
		Key:          aws.String("copy"),
		CopySource:   aws.String(bucket + "/source"),
		StorageClass: types.StorageClass("COLD"),
	})
	g.Assert(t.Name()+"_copy_class", apiErrorOf(t, err))
}
