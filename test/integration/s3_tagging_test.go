//go:build integration

package integration

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/sivchari/golden"
)

func s3Tags(keysAndValues ...string) []types.Tag {
	var tags []types.Tag
	for i := 0; i < len(keysAndValues); i += 2 {
		tags = append(tags, types.Tag{Key: aws.String(keysAndValues[i]), Value: aws.String(keysAndValues[i+1])})
	}

	return tags
}

// A bucket's tag set is stored with CreateBucket, replaced as a whole and
// removed, and a bucket without one is NoSuchTagSet.
func TestS3_BucketTagging(t *testing.T) {
	client := newS3Client(t)
	ctx := t.Context()
	bucket := aws.String("test-bucket-tagging")
	g := golden.New(t, golden.WithIgnoreFields("ResultMetadata"))

	get := func() (*s3.GetBucketTaggingOutput, error) {
		return client.GetBucketTagging(ctx, &s3.GetBucketTaggingInput{Bucket: bucket})
	}
	put := func(tags []types.Tag) error {
		_, err := client.PutBucketTagging(ctx, &s3.PutBucketTaggingInput{Bucket: bucket, Tagging: &types.Tagging{TagSet: tags}})

		return err
	}
	assertTags := func(name string) {
		t.Helper()

		got, err := get()
		if err != nil {
			t.Fatalf("GetBucketTagging: %v", err)
		}

		g.Assert(t.Name()+name, got.TagSet)
	}

	// Before the bucket exists.
	_, err := get()
	assertS3ErrorCode(t, err, "NoSuchBucket")

	// Keys that differ in case are different tags.
	if _, err := client.CreateBucket(ctx, &s3.CreateBucketInput{
		Bucket:                    bucket,
		CreateBucketConfiguration: &types.CreateBucketConfiguration{Tags: s3Tags("env", "dev", "Env", "prod")},
	}); err != nil {
		t.Fatalf("failed to create bucket: %v", err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteBucket(context.Background(), &s3.DeleteBucketInput{Bucket: bucket})
	})

	assertTags("_created")

	if err := put(s3Tags("team", "platform")); err != nil {
		t.Fatalf("PutBucketTagging: %v", err)
	}

	assertS3ErrorCode(t, put(s3Tags("env", "dev", "env", "prod")), "InvalidTag")
	assertMalformedXML(t, "/test-bucket-tagging?tagging")
	assertTags("_replaced")

	for range 2 {
		if _, err := client.DeleteBucketTagging(ctx, &s3.DeleteBucketTaggingInput{Bucket: bucket}); err != nil {
			t.Fatalf("DeleteBucketTagging: %v", err)
		}
	}

	_, err = get()
	assertS3ErrorCode(t, err, "NoSuchTagSet")

	// A CreateBucket body that is not XML creates no bucket.
	assertMalformedXML(t, "/test-bucket-tagging-malformed")

	_, err = client.GetBucketTagging(ctx, &s3.GetBucketTaggingInput{Bucket: aws.String("test-bucket-tagging-malformed")})
	assertS3ErrorCode(t, err, "NoSuchBucket")
}

// assertMalformedXML requires a PUT of broken XML, which the SDK cannot send,
// to be refused.
func assertMalformedXML(t *testing.T, target string) {
	t.Helper()

	req, err := http.NewRequestWithContext(t.Context(), http.MethodPut, testEndpoint()+target, strings.NewReader("<unclosed"))
	if err != nil {
		t.Fatal(err)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}

	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusBadRequest || !strings.Contains(string(body), "<Code>MalformedXML</Code>") {
		t.Errorf("PUT %s = %d %s, want 400 MalformedXML", target, resp.StatusCode, body)
	}
}

// An object's tag set is stored with PutObject, replaced as a whole and
// removed without touching the object.
func TestS3_ObjectTagging(t *testing.T) {
	client := newS3Client(t)
	ctx := t.Context()
	bucket := aws.String("test-object-tagging")
	key := aws.String("tagged")
	g := golden.New(t, golden.WithIgnoreFields("ResultMetadata"))

	if _, err := client.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: bucket}); err != nil {
		t.Fatalf("failed to create bucket: %v", err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteObject(context.Background(), &s3.DeleteObjectInput{Bucket: bucket, Key: key})
		_, _ = client.DeleteBucket(context.Background(), &s3.DeleteBucketInput{Bucket: bucket})
	})

	putObject := func(tagging string) error {
		_, err := client.PutObject(ctx, &s3.PutObjectInput{
			Bucket: bucket, Key: key, Body: strings.NewReader("keep-me"), Tagging: aws.String(tagging),
		})

		return err
	}
	putTags := func(key *string, tags []types.Tag) error {
		_, err := client.PutObjectTagging(ctx, &s3.PutObjectTaggingInput{Bucket: bucket, Key: key, Tagging: &types.Tagging{TagSet: tags}})

		return err
	}
	assertTags := func(name string) {
		t.Helper()

		got, err := client.GetObjectTagging(ctx, &s3.GetObjectTaggingInput{Bucket: bucket, Key: key})
		if err != nil {
			t.Fatalf("GetObjectTagging: %v", err)
		}

		g.Assert(t.Name()+name, got.TagSet)
	}

	assertS3ErrorCode(t, putObject("env=dev&env=prod"), "InvalidTag")
	assertS3ErrorCode(t, putTags(key, s3Tags("a", "b")), "NoSuchKey")

	if err := putObject("env=dev&Env=prod"); err != nil {
		t.Fatalf("PutObject: %v", err)
	}

	assertTags("_put_object")

	if err := putTags(key, s3Tags("team", "platform")); err != nil {
		t.Fatalf("PutObjectTagging: %v", err)
	}

	assertS3ErrorCode(t, putTags(key, s3Tags("env", "dev", "env", "prod")), "InvalidTag")
	assertTags("_put_tagging")

	for range 2 {
		if _, err := client.DeleteObjectTagging(ctx, &s3.DeleteObjectTaggingInput{Bucket: bucket, Key: key}); err != nil {
			t.Fatalf("DeleteObjectTagging: %v", err)
		}
	}

	assertTags("_deleted")

	got, err := client.GetObject(ctx, &s3.GetObjectInput{Bucket: bucket, Key: key})
	if err != nil {
		t.Fatalf("GetObject: %v", err)
	}

	defer got.Body.Close()

	if body, _ := io.ReadAll(got.Body); string(body) != "keep-me" {
		t.Errorf("body = %q after tagging, want keep-me", body)
	}

	_, err = client.DeleteObjectTagging(ctx, &s3.DeleteObjectTaggingInput{Bucket: bucket, Key: aws.String("missing")})
	assertS3ErrorCode(t, err, "NoSuchKey")

	_, err = client.DeleteObjectTagging(ctx, &s3.DeleteObjectTaggingInput{Bucket: aws.String("test-object-tagging-no-bucket"), Key: key})
	assertS3ErrorCode(t, err, "NoSuchBucket")
}
