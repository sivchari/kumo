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
