//go:build integration

package integration

import (
	"errors"
	"sort"
	"strconv"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	s3types "github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/aws-sdk-go-v2/service/s3control"
	"github.com/aws/aws-sdk-go-v2/service/s3control/types"
	"github.com/aws/smithy-go"
	"github.com/sivchari/golden"
)

const s3ControlTaggingAccountID = "123456789012"

// s3ControlTagError is the part of an API error that identifies the refusal.
type s3ControlTagError struct {
	Code    string
	Message string
}

// newTaggedBucket creates a bucket that is deleted on cleanup and returns its
// name and ARN.
func newTaggedBucket(t *testing.T, s3Client *s3.Client) (string, string) {
	t.Helper()

	name := uniqueName("s3c-tag")

	_, err := s3Client.CreateBucket(t.Context(), &s3.CreateBucketInput{Bucket: aws.String(name)})
	if err != nil {
		t.Fatalf("failed to create bucket: %v", err)
	}

	t.Cleanup(func() {
		_, _ = s3Client.DeleteBucketTagging(t.Context(), &s3.DeleteBucketTaggingInput{Bucket: aws.String(name)})
		_, _ = s3Client.DeleteBucket(t.Context(), &s3.DeleteBucketInput{Bucket: aws.String(name)})
	})

	return name, "arn:aws:s3:::" + name
}

func tagResource(t *testing.T, client *s3control.Client, arn string, tags ...types.Tag) {
	t.Helper()

	_, err := client.TagResource(t.Context(), &s3control.TagResourceInput{
		AccountId:   aws.String(s3ControlTaggingAccountID),
		ResourceArn: aws.String(arn),
		Tags:        tags,
	})
	if err != nil {
		t.Fatalf("failed to tag %s: %v", arn, err)
	}
}

func untagResource(t *testing.T, client *s3control.Client, arn string, keys ...string) {
	t.Helper()

	_, err := client.UntagResource(t.Context(), &s3control.UntagResourceInput{
		AccountId:   aws.String(s3ControlTaggingAccountID),
		ResourceArn: aws.String(arn),
		TagKeys:     keys,
	})
	if err != nil {
		t.Fatalf("failed to untag %s: %v", arn, err)
	}
}

func listResourceTags(t *testing.T, client *s3control.Client, arn string) *s3control.ListTagsForResourceOutput {
	t.Helper()

	out, err := client.ListTagsForResource(t.Context(), &s3control.ListTagsForResourceInput{
		AccountId:   aws.String(s3ControlTaggingAccountID),
		ResourceArn: aws.String(arn),
	})
	if err != nil {
		t.Fatalf("failed to list tags of %s: %v", arn, err)
	}

	return out
}

func s3ControlTag(key, value string) types.Tag {
	return types.Tag{Key: aws.String(key), Value: aws.String(value)}
}

// apiError extracts the code and message of the API error in err.
func apiError(t *testing.T, err error) s3ControlTagError {
	t.Helper()

	var apiErr smithy.APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("expected an API error, got %v", err)
	}

	return s3ControlTagError{Code: apiErr.ErrorCode(), Message: apiErr.ErrorMessage()}
}

func TestS3Control_TagResourceLifecycle(t *testing.T) {
	client := newS3ControlClient(t)
	_, arn := newTaggedBucket(t, newS3Client(t))

	g := golden.New(t, golden.WithIgnoreFields("ResultMetadata"))

	g.Assert(t.Name()+"_empty", listResourceTags(t, client, arn))

	tagResource(t, client, arn, s3ControlTag("env", "dev"), s3ControlTag("team", "core"))
	g.Assert(t.Name()+"_tagged", listResourceTags(t, client, arn))

	// Tagging merges: it overwrites env, adds owner and keeps team.
	tagResource(t, client, arn, s3ControlTag("env", "prod"), s3ControlTag("owner", "kumo"))
	g.Assert(t.Name()+"_merged", listResourceTags(t, client, arn))

	// Untagging removes only the named keys and ignores unknown ones.
	untagResource(t, client, arn, "team", "missing")
	g.Assert(t.Name()+"_untagged", listResourceTags(t, client, arn))

	untagResource(t, client, arn, "env", "owner")
	g.Assert(t.Name()+"_cleared", listResourceTags(t, client, arn))
}

func TestS3Control_TagResourceS3RoundTrip(t *testing.T) {
	client := newS3ControlClient(t)
	s3Client := newS3Client(t)
	ctx := t.Context()

	g := golden.New(t, golden.WithIgnoreFields("ResultMetadata"))

	// S3 -> S3 Control: tags put through the S3 API are listed by S3 Control.
	bucket, arn := newTaggedBucket(t, s3Client)

	_, err := s3Client.PutBucketTagging(ctx, &s3.PutBucketTaggingInput{
		Bucket: aws.String(bucket),
		Tagging: &s3types.Tagging{TagSet: []s3types.Tag{
			{Key: aws.String("from"), Value: aws.String("s3")},
			{Key: aws.String("shared"), Value: aws.String("1")},
		}},
	})
	if err != nil {
		t.Fatalf("failed to put bucket tagging: %v", err)
	}

	g.Assert(t.Name()+"_s3_to_s3control", listResourceTags(t, client, arn))

	// S3 Control -> S3: tags written by S3 Control are returned by the S3 API.
	tagResource(t, client, arn, s3ControlTag("from", "s3control"), s3ControlTag("added", "yes"))
	untagResource(t, client, arn, "shared")

	got, err := s3Client.GetBucketTagging(ctx, &s3.GetBucketTaggingInput{Bucket: aws.String(bucket)})
	if err != nil {
		t.Fatalf("failed to get bucket tagging: %v", err)
	}

	sort.Slice(got.TagSet, func(i, j int) bool { return aws.ToString(got.TagSet[i].Key) < aws.ToString(got.TagSet[j].Key) })
	g.Assert(t.Name()+"_s3control_to_s3", got)

	// S3 DeleteBucketTagging is visible to S3 Control.
	_, err = s3Client.DeleteBucketTagging(ctx, &s3.DeleteBucketTaggingInput{Bucket: aws.String(bucket)})
	if err != nil {
		t.Fatalf("failed to delete bucket tagging: %v", err)
	}

	g.Assert(t.Name()+"_after_s3_delete", listResourceTags(t, client, arn))

	// Removing the last tag through S3 Control leaves no S3 tag set.
	tagResource(t, client, arn, s3ControlTag("last", "one"))
	untagResource(t, client, arn, "last")

	_, err = s3Client.GetBucketTagging(ctx, &s3.GetBucketTaggingInput{Bucket: aws.String(bucket)})
	if err == nil {
		t.Fatal("expected NoSuchTagSet after removing every tag, got nil")
	}

	g.Assert(t.Name()+"_after_untag_all_s3_error", apiError(t, err).Code)
}

func TestS3Control_TagResourceErrors(t *testing.T) {
	client := newS3ControlClient(t)
	_, arn := newTaggedBucket(t, newS3Client(t))

	g := golden.New(t, golden.WithIgnoreFields("ResultMetadata"))
	ctx := t.Context()

	tag := func(resourceArn string, tags ...types.Tag) error {
		_, err := client.TagResource(ctx, &s3control.TagResourceInput{
			AccountId:   aws.String(s3ControlTaggingAccountID),
			ResourceArn: aws.String(resourceArn),
			Tags:        tags,
		})

		return err
	}

	list := func(resourceArn string) error {
		_, err := client.ListTagsForResource(ctx, &s3control.ListTagsForResourceInput{
			AccountId:   aws.String(s3ControlTaggingAccountID),
			ResourceArn: aws.String(resourceArn),
		})

		return err
	}

	untag := func(resourceArn string) error {
		_, err := client.UntagResource(ctx, &s3control.UntagResourceInput{
			AccountId:   aws.String(s3ControlTaggingAccountID),
			ResourceArn: aws.String(resourceArn),
			TagKeys:     []string{"k"},
		})

		return err
	}

	missing := "arn:aws:s3:::s3c-tag-does-not-exist"
	regional := "arn:aws:s3:us-east-1:" + s3ControlTaggingAccountID + ":bucket/some-bucket"
	accessPoint := "arn:aws:s3:us-east-1:" + s3ControlTaggingAccountID + ":accesspoint/some-ap"

	g.Assert(t.Name()+"_tag_missing_bucket", apiError(t, tag(missing, s3ControlTag("k", "v"))))
	g.Assert(t.Name()+"_list_missing_bucket", apiError(t, list(missing)))
	g.Assert(t.Name()+"_untag_missing_bucket", apiError(t, untag(missing)))
	g.Assert(t.Name()+"_list_not_an_arn", apiError(t, list("not-an-arn")))
	g.Assert(t.Name()+"_list_regional_bucket_arn", apiError(t, list(regional)))
	g.Assert(t.Name()+"_tag_unsupported_resource", apiError(t, tag(accessPoint, s3ControlTag("k", "v"))))
	g.Assert(t.Name()+"_invalid_tag_key", apiError(t, tag(arn, s3ControlTag("bad#key", "v"))))
	g.Assert(t.Name()+"_duplicate_tag_key", apiError(t, tag(arn, s3ControlTag("k", "1"), s3ControlTag("k", "2"))))

	tooMany := make([]types.Tag, 0, 51)
	for i := range 51 {
		tooMany = append(tooMany, s3ControlTag("key"+strconv.Itoa(i), "v"))
	}

	g.Assert(t.Name()+"_too_many_tags", apiError(t, tag(arn, tooMany...)))

	// A refused request leaves the tag set untouched.
	g.Assert(t.Name()+"_unchanged", listResourceTags(t, client, arn))
}
