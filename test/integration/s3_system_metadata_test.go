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

func TestS3_SystemMetadata_PutObject(t *testing.T) {
	client := newS3Client(t)
	ctx := t.Context()
	bucket := newSystemMetadataBucket(t, client, "test-system-metadata-put")
	key := "report.txt"
	g := golden.New(t, golden.WithIgnoreFields("ResultMetadata", "LastModified", "Body"))

	if _, err := client.PutObject(ctx, systemMetadataPut(bucket, key)); err != nil {
		t.Fatalf("failed to put object: %v", err)
	}

	assertHeadObject(t, client, t.Name()+"_head", bucket, key)

	get, err := client.GetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(bucket), Key: aws.String(key)})
	if err != nil {
		t.Fatalf("failed to get object: %v", err)
	}

	defer get.Body.Close()

	g.Assert(t.Name()+"_get", get)

	ranged, err := client.GetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(bucket), Key: aws.String(key), Range: aws.String("bytes=0-1")})
	if err != nil {
		t.Fatalf("failed to get a range: %v", err)
	}

	defer ranged.Body.Close()

	g.Assert(t.Name()+"_get_range", ranged)

	_, err = client.GetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(bucket), Key: aws.String(key), IfNoneMatch: get.ETag})

	var notModified *awshttp.ResponseError
	if !errors.As(err, &notModified) {
		t.Fatalf("conditional GetObject error = %v, want a response error", err)
	}

	g.Assert(t.Name()+"_not_modified", map[string]any{
		"status":       notModified.HTTPStatusCode(),
		"cacheControl": notModified.Response.Header.Get("Cache-Control"),
		"expires":      notModified.Response.Header.Get("Expires"),
	})

	overridden, err := client.GetObject(ctx, &s3.GetObjectInput{
		Bucket:                     aws.String(bucket),
		Key:                        aws.String(key),
		ResponseCacheControl:       aws.String("no-store"),
		ResponseContentDisposition: aws.String("inline"),
		ResponseContentEncoding:    aws.String("identity"),
		ResponseContentLanguage:    aws.String("fr"),
		ResponseContentType:        aws.String("application/json"),
		ResponseExpires:            aws.Time(systemMetadataExpires.AddDate(1, 0, 0)),
	})
	if err != nil {
		t.Fatalf("failed to get object with overrides: %v", err)
	}

	defer overridden.Body.Close()

	g.Assert(t.Name()+"_get_overridden", overridden)

	head, err := client.HeadObject(ctx, &s3.HeadObjectInput{
		Bucket:                     aws.String(bucket),
		Key:                        aws.String(key),
		ResponseCacheControl:       aws.String("no-store"),
		ResponseContentDisposition: aws.String("inline"),
		ResponseContentType:        aws.String("application/json"),
	})
	if err != nil {
		t.Fatalf("failed to head object with overrides: %v", err)
	}

	g.Assert(t.Name()+"_head_overridden", head)

	listed, err := client.ListObjectsV2(ctx, &s3.ListObjectsV2Input{Bucket: aws.String(bucket)})
	if err != nil {
		t.Fatalf("failed to list objects: %v", err)
	}

	g.Assert(t.Name()+"_list", listed)
}

func TestS3_SystemMetadata_CopyObject(t *testing.T) {
	client := newS3Client(t)
	ctx := t.Context()
	bucket := newSystemMetadataBucket(t, client, "test-system-metadata-copy")
	source := "source.txt"

	if _, err := client.PutObject(ctx, systemMetadataPut(bucket, source)); err != nil {
		t.Fatalf("failed to put object: %v", err)
	}

	copies := []struct {
		name  string
		input s3.CopyObjectInput
	}{
		{name: "kept", input: s3.CopyObjectInput{}},
		{name: "kept_with_own_class_and_redirect", input: s3.CopyObjectInput{
			CacheControl:            aws.String("ignored by the COPY directive"),
			WebsiteRedirectLocation: aws.String("https://example.com/"),
			StorageClass:            types.StorageClassOnezoneIa,
		}},
		{name: "replaced", input: s3.CopyObjectInput{
			MetadataDirective: types.MetadataDirectiveReplace,
			CacheControl:      aws.String("no-cache"),
		}},
	}

	for _, c := range copies {
		input := c.input
		input.Bucket = aws.String(bucket)
		input.Key = aws.String(c.name)
		input.CopySource = aws.String(bucket + "/" + source)

		if _, err := client.CopyObject(ctx, &input); err != nil {
			t.Fatalf("failed to copy object: %v", err)
		}

		assertHeadObject(t, client, t.Name()+"_"+c.name, bucket, c.name)
	}
}

func TestS3_SystemMetadata_MultipartUpload(t *testing.T) {
	client := newS3Client(t)
	ctx := t.Context()
	bucket := newSystemMetadataBucket(t, client, "test-system-metadata-multipart")
	key := "parts.txt"
	put := systemMetadataPut(bucket, key)
	g := golden.New(t, golden.WithIgnoreFields("ResultMetadata", "LastModified", "UploadId", "Initiated", "NextUploadIdMarker"))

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

	g.Assert(t.Name()+"_uploads", uploads)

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

	versions, err := client.ListObjectVersions(ctx, &s3.ListObjectVersionsInput{Bucket: aws.String(bucket)})
	if err != nil {
		t.Fatalf("failed to list object versions: %v", err)
	}

	g.Assert(t.Name()+"_versions", versions)
}

func TestS3_SystemMetadata_PostForm(t *testing.T) {
	client := newS3Client(t)
	bucket := newSystemMetadataBucket(t, client, "test-system-metadata-post")
	key := "form.txt"
	// Field names are matched without regard to case.
	fields := map[string]string{
		"Cache-Control":                   "max-age=60",
		"content-disposition":             "inline",
		"Content-Encoding":                "aws-chunked, gzip",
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
	source := "source.txt"
	g := golden.New(t)

	if _, err := client.PutObject(ctx, &s3.PutObjectInput{Bucket: aws.String(bucket), Key: aws.String(source)}); err != nil {
		t.Fatalf("failed to put object: %v", err)
	}

	const unknownClass = types.StorageClass("COLD")

	_, err := client.PutObject(ctx, &s3.PutObjectInput{Bucket: aws.String(bucket), Key: aws.String("put"), StorageClass: unknownClass})
	g.Assert(t.Name()+"_put_class", apiErrorOf(t, err))

	_, err = client.PutObject(ctx, &s3.PutObjectInput{
		Bucket: aws.String(bucket), Key: aws.String("put"), WebsiteRedirectLocation: aws.String("index.html"),
	})
	g.Assert(t.Name()+"_put_redirect", apiErrorOf(t, err))

	_, err = client.CreateMultipartUpload(ctx, &s3.CreateMultipartUploadInput{
		Bucket: aws.String(bucket), Key: aws.String("parts"), StorageClass: unknownClass,
	})
	g.Assert(t.Name()+"_multipart_class", apiErrorOf(t, err))

	_, err = client.CopyObject(ctx, &s3.CopyObjectInput{
		Bucket: aws.String(bucket), Key: aws.String("copy"), CopySource: aws.String(bucket + "/" + source), StorageClass: unknownClass,
	})
	g.Assert(t.Name()+"_copy_class", apiErrorOf(t, err))

	listed, err := client.ListObjectsV2(ctx, &s3.ListObjectsV2Input{Bucket: aws.String(bucket)})
	if err != nil {
		t.Fatalf("failed to list objects: %v", err)
	}

	g.Assert(t.Name()+"_nothing_stored", aws.ToInt32(listed.KeyCount))
}
