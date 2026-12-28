//go:build integration

package integration

import (
	"context"
	"io"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/sivchari/golden"
)

// CopyObject copies the body, metadata and tags of the source it names, unless
// a directive says to replace them.
func TestS3_CopyObject(t *testing.T) {
	client := newS3Client(t)
	ctx := t.Context()
	bucket := aws.String("test-copy-object")
	source := aws.String("test-copy-object/source%20file.txt")
	g := golden.New(t, golden.WithIgnoreFields("ResultMetadata", "LastModified", "VersionId", "Body", "ETag"))

	if _, err := client.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: bucket}); err != nil {
		t.Fatalf("failed to create bucket: %v", err)
	}

	t.Cleanup(func() { cleanupBucketVersions(t, client, *bucket) })

	if _, err := client.PutBucketVersioning(ctx, &s3.PutBucketVersioningInput{
		Bucket:                  bucket,
		VersioningConfiguration: &types.VersioningConfiguration{Status: types.BucketVersioningStatusEnabled},
	}); err != nil {
		t.Fatalf("failed to enable versioning: %v", err)
	}

	put := func(body string) *s3.PutObjectOutput {
		t.Helper()

		out, err := client.PutObject(ctx, &s3.PutObjectInput{
			Bucket: bucket, Key: aws.String("source file.txt"), Body: strings.NewReader(body),
			ContentType: aws.String("text/plain"), Metadata: map[string]string{"color": "blue"}, Tagging: aws.String("color=blue"),
		})
		if err != nil {
			t.Fatalf("PutObject: %v", err)
		}

		return out
	}

	// assertCopy asserts the body, headers and tags of a copy.
	assertCopy := func(name, key, wantBody string) {
		t.Helper()

		got, err := client.GetObject(ctx, &s3.GetObjectInput{Bucket: bucket, Key: aws.String(key)})
		if err != nil {
			t.Fatalf("GetObject: %v", err)
		}

		defer got.Body.Close()

		if body, _ := io.ReadAll(got.Body); string(body) != wantBody {
			t.Errorf("%s body = %q, want %q", key, body, wantBody)
		}

		tags, err := client.GetObjectTagging(ctx, &s3.GetObjectTaggingInput{Bucket: bucket, Key: aws.String(key)})
		if err != nil {
			t.Fatalf("GetObjectTagging: %v", err)
		}

		g.Assert(t.Name()+name, map[string]any{"contentType": got.ContentType, "metadata": got.Metadata, "tags": tags.TagSet})
	}

	old := put("old body")
	latest := put("new body")

	if _, err := client.CopyObject(ctx, &s3.CopyObjectInput{Bucket: bucket, Key: aws.String("copied"), CopySource: source}); err != nil {
		t.Fatalf("CopyObject: %v", err)
	}

	assertCopy("_copied", "copied", "new body")

	if _, err := client.CopyObject(ctx, &s3.CopyObjectInput{
		Bucket: bucket, Key: aws.String("replaced"), CopySource: source,
		MetadataDirective: types.MetadataDirectiveReplace, ContentType: aws.String("application/json"),
		Metadata:         map[string]string{"color": "red"},
		TaggingDirective: types.TaggingDirectiveReplace, Tagging: aws.String("color=red"),
	}); err != nil {
		t.Fatalf("CopyObject with REPLACE: %v", err)
	}

	assertCopy("_replaced", "replaced", "new body")

	versioned, err := client.CopyObject(ctx, &s3.CopyObjectInput{
		Bucket: bucket, Key: aws.String("older"), CopySource: aws.String(*source + "?versionId=" + aws.ToString(old.VersionId)),
	})
	if err != nil {
		t.Fatalf("CopyObject of a version: %v", err)
	}

	if aws.ToString(versioned.CopySourceVersionId) != aws.ToString(old.VersionId) {
		t.Errorf("CopySourceVersionId = %q, want %q", aws.ToString(versioned.CopySourceVersionId), aws.ToString(old.VersionId))
	}

	assertCopy("_older", "older", "old body")

	// UploadPartCopy reads the version its source names too.
	upload, err := client.CreateMultipartUpload(ctx, &s3.CreateMultipartUploadInput{Bucket: bucket, Key: aws.String("older-part")})
	if err != nil {
		t.Fatalf("CreateMultipartUpload: %v", err)
	}

	part, err := client.UploadPartCopy(ctx, &s3.UploadPartCopyInput{
		Bucket: bucket, Key: aws.String("older-part"), UploadId: upload.UploadId, PartNumber: aws.Int32(1),
		CopySource: aws.String(*source + "?versionId=" + aws.ToString(old.VersionId)),
	})
	if err != nil {
		t.Fatalf("UploadPartCopy of a version: %v", err)
	}

	if _, err := client.CompleteMultipartUpload(ctx, &s3.CompleteMultipartUploadInput{
		Bucket: bucket, Key: aws.String("older-part"), UploadId: upload.UploadId,
		MultipartUpload: &types.CompletedMultipartUpload{Parts: []types.CompletedPart{{PartNumber: aws.Int32(1), ETag: part.CopyPartResult.ETag}}},
	}); err != nil {
		t.Fatalf("CompleteMultipartUpload: %v", err)
	}

	got, err := client.GetObject(ctx, &s3.GetObjectInput{Bucket: bucket, Key: aws.String("older-part")})
	if err != nil {
		t.Fatalf("GetObject: %v", err)
	}

	defer got.Body.Close()

	if body, _ := io.ReadAll(got.Body); string(body) != "old body" {
		t.Errorf("UploadPartCopy of a version copied %q, want %q", body, "old body")
	}

	for name, refused := range map[string]struct {
		code  string
		input s3.CopyObjectInput
	}{
		"the source matches":         {"PreconditionFailed", s3.CopyObjectInput{CopySourceIfNoneMatch: latest.ETag}},
		"unknown metadata directive": {"InvalidArgument", s3.CopyObjectInput{MetadataDirective: "MERGE"}},
		"unknown tagging directive":  {"InvalidArgument", s3.CopyObjectInput{TaggingDirective: "MERGE"}},
		"duplicate tag keys": {"InvalidTag", s3.CopyObjectInput{
			TaggingDirective: types.TaggingDirectiveReplace, Tagging: aws.String("a=1&a=2"),
		}},
	} {
		refused.input.Bucket, refused.input.Key, refused.input.CopySource = bucket, aws.String("refused"), source
		_, err := client.CopyObject(ctx, &refused.input)
		t.Run(name, func(t *testing.T) { assertS3ErrorCode(t, err, refused.code) })
	}

	_, err = client.HeadObject(context.Background(), &s3.HeadObjectInput{Bucket: bucket, Key: aws.String("refused")})
	assertS3ErrorCode(t, err, "NotFound")
}

// A copy takes the encryption of its request, else the default of the
// destination bucket, and never that of its source; PutObject does the same.
func TestS3_ServerSideEncryption(t *testing.T) {
	client := newS3Client(t)
	ctx := t.Context()
	bucket := aws.String("test-server-side-encryption")
	g := golden.New(t)

	if _, err := client.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: bucket}); err != nil {
		t.Fatalf("failed to create bucket: %v", err)
	}

	t.Cleanup(func() {
		for _, key := range []string{"kms", "plain-copy", "defaulted", "default-copy", "requested", "requested-copy"} {
			_, _ = client.DeleteObject(context.Background(), &s3.DeleteObjectInput{Bucket: bucket, Key: aws.String(key)})
		}

		_, _ = client.DeleteBucket(context.Background(), &s3.DeleteBucketInput{Bucket: bucket})
	})

	put := func(key string, sse types.ServerSideEncryption, kmsKey *string) {
		t.Helper()

		if _, err := client.PutObject(ctx, &s3.PutObjectInput{
			Bucket: bucket, Key: aws.String(key), Body: strings.NewReader("x"), ServerSideEncryption: sse, SSEKMSKeyId: kmsKey,
		}); err != nil {
			t.Fatalf("PutObject(%s): %v", key, err)
		}
	}
	copyOf := func(source, key string, sse types.ServerSideEncryption) {
		t.Helper()

		if _, err := client.CopyObject(ctx, &s3.CopyObjectInput{
			Bucket: bucket, Key: aws.String(key), CopySource: aws.String(*bucket + "/" + source), ServerSideEncryption: sse,
		}); err != nil {
			t.Fatalf("CopyObject(%s): %v", key, err)
		}
	}
	assertEncryption := func(key string) {
		t.Helper()

		got, err := client.GetObject(ctx, &s3.GetObjectInput{Bucket: bucket, Key: aws.String(key)})
		if err != nil {
			t.Fatalf("GetObject(%s): %v", key, err)
		}

		_ = got.Body.Close()

		g.Assert(t.Name()+"_"+key, map[string]any{"sse": got.ServerSideEncryption, "kmsKey": got.SSEKMSKeyId})
	}

	put("kms", types.ServerSideEncryptionAwsKms, aws.String("request-key"))
	assertEncryption("kms")
	copyOf("kms", "plain-copy", "")
	assertEncryption("plain-copy")

	if _, err := client.PutBucketEncryption(ctx, &s3.PutBucketEncryptionInput{
		Bucket: bucket,
		ServerSideEncryptionConfiguration: &types.ServerSideEncryptionConfiguration{Rules: []types.ServerSideEncryptionRule{{
			ApplyServerSideEncryptionByDefault: &types.ServerSideEncryptionByDefault{
				SSEAlgorithm: types.ServerSideEncryptionAwsKms, KMSMasterKeyID: aws.String("bucket-key"),
			},
		}}},
	}); err != nil {
		t.Fatalf("PutBucketEncryption: %v", err)
	}

	put("defaulted", "", nil)
	assertEncryption("defaulted")
	copyOf("kms", "default-copy", "")
	assertEncryption("default-copy")
	put("requested", types.ServerSideEncryptionAes256, nil)
	assertEncryption("requested")
	copyOf("kms", "requested-copy", types.ServerSideEncryptionAes256)
	assertEncryption("requested-copy")
}
