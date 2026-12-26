//go:build integration

package integration

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

func TestCLI_S3_CpUploadsFile(t *testing.T) {
	const (
		bucket  = "test-cli-s3-cp"
		key     = "page.html"
		content = "<h1>Hello, CLI S3!</h1>"
	)

	client := newS3Client(t)

	runCLI(t, "s3", "mb", "s3://"+bucket)
	t.Cleanup(func() {
		_, _ = client.DeleteObject(context.Background(), &s3.DeleteObjectInput{Bucket: aws.String(bucket), Key: aws.String(key)})
		_, _ = client.DeleteBucket(context.Background(), &s3.DeleteBucketInput{Bucket: aws.String(bucket)})
	})

	file := filepath.Join(t.TempDir(), key)
	if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	runCLI(t, "s3", "cp", file, "s3://"+bucket)

	out, err := client.GetObject(t.Context(), &s3.GetObjectInput{Bucket: aws.String(bucket), Key: aws.String(key)})
	if err != nil {
		t.Fatalf("get uploaded object: %v", err)
	}
	defer func() { _ = out.Body.Close() }()

	body, err := io.ReadAll(out.Body)
	if err != nil {
		t.Fatalf("read uploaded object: %v", err)
	}

	if string(body) != content {
		t.Errorf("body = %q, want %q", body, content)
	}

	if got := aws.ToString(out.ContentType); got != "text/html" {
		t.Errorf("content type = %q, want text/html", got)
	}
}
