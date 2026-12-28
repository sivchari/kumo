//go:build integration

package integration

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
)

// newRequestBucket returns a client and a new bucket, which is emptied and
// removed with the test.
func newRequestBucket(t *testing.T, bucket string) *s3.Client {
	t.Helper()

	client := newS3Client(t)
	if _, err := client.CreateBucket(t.Context(), &s3.CreateBucketInput{Bucket: aws.String(bucket)}); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		out, _ := client.ListObjectsV2(context.Background(), &s3.ListObjectsV2Input{Bucket: aws.String(bucket)})
		if out != nil {
			for _, object := range out.Contents {
				_, _ = client.DeleteObject(context.Background(), &s3.DeleteObjectInput{Bucket: aws.String(bucket), Key: object.Key})
			}
		}

		_, _ = client.DeleteBucket(context.Background(), &s3.DeleteBucketInput{Bucket: aws.String(bucket)})
	})

	return client
}

// manyTags returns n tags as the value of x-amz-tagging and as a POST form's
// XML document.
func manyTags(n int) (header, document string) {
	var pairs []string

	var tags strings.Builder

	for i := range n {
		pairs = append(pairs, fmt.Sprintf("k%d=v", i))
		fmt.Fprintf(&tags, "<Tag><Key>k%d</Key><Value>v</Value></Tag>", i)
	}

	return strings.Join(pairs, "&"), "<Tagging><TagSet>" + tags.String() + "</TagSet></Tagging>"
}

// A tag set S3 refuses fails the upload, and no object is stored without it.
func TestS3_PutObject_RefusesATagSetBeforeStoring(t *testing.T) {
	bucket := "test-refused-tags"
	client := newRequestBucket(t, bucket)
	elevenTags, _ := manyTags(11)

	for name, refused := range map[string]struct{ tagging, code string }{
		"broken escape": {"a=%zz", "InvalidArgument"},
		"eleven tags":   {elevenTags, "BadRequest"},
		"long key":      {strings.Repeat("k", 129) + "=v", "InvalidTag"},
		"long value":    {"k=" + strings.Repeat("v", 257), "InvalidTag"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := client.PutObject(t.Context(), &s3.PutObjectInput{
				Bucket: aws.String(bucket), Key: aws.String(name), Body: strings.NewReader("body"), Tagging: aws.String(refused.tagging),
			})
			assertS3Error(t, err, refused.code, http.StatusBadRequest)
			assertObjectAbsent(t, client, bucket, name)
		})
	}
}

// The other writes that take tags hold them to the same limits.
func TestS3_Tagging_LimitsApplyToEveryWrite(t *testing.T) {
	bucket := "test-tag-limits"
	client := newRequestBucket(t, bucket)
	elevenTags, document := manyTags(11)

	if _, err := client.PutObject(t.Context(), &s3.PutObjectInput{
		Bucket: aws.String(bucket), Key: aws.String("source"), Body: strings.NewReader("body"),
	}); err != nil {
		t.Fatal(err)
	}

	t.Run("copy", func(t *testing.T) {
		_, err := client.CopyObject(t.Context(), &s3.CopyObjectInput{
			Bucket: aws.String(bucket), Key: aws.String("copy"), CopySource: aws.String(bucket + "/source"),
			TaggingDirective: types.TaggingDirectiveReplace, Tagging: aws.String(elevenTags),
		})
		assertS3Error(t, err, "BadRequest", http.StatusBadRequest)
		assertObjectAbsent(t, client, bucket, "copy")
	})

	t.Run("put tagging", func(t *testing.T) {
		var tags []types.Tag
		for i := range 11 {
			tags = append(tags, types.Tag{Key: aws.String(fmt.Sprintf("k%d", i)), Value: aws.String("v")})
		}

		_, err := client.PutObjectTagging(t.Context(), &s3.PutObjectTaggingInput{
			Bucket: aws.String(bucket), Key: aws.String("source"), Tagging: &types.Tagging{TagSet: tags},
		})
		assertS3Error(t, err, "BadRequest", http.StatusBadRequest)
	})

	for name, refused := range map[string]struct{ tagging, code, message string }{
		"posted tags":   {document, "BadRequest", "Object tags cannot be greater than 10"},
		"posted broken": {"<Tagging>", "MalformedXML", "Invalid XML in request body"},
	} {
		t.Run(name, func(t *testing.T) {
			fields := map[string]string{"tagging": refused.tagging}
			presigned := presignPost(t, bucket, "posted", map[string]string{"tagging": refused.tagging})

			resp := postPresignedForm(t, presigned, []byte("body"), fields)
			readS3Error(t, resp, http.StatusBadRequest, refused.code, refused.message)
			assertObjectAbsent(t, client, bucket, "posted")
		})
	}
}
