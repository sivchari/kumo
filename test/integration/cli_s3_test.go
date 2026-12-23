//go:build integration

package integration

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/sivchari/golden"
)

func TestCLI_S3_CpUploadsFile(t *testing.T) {
	const (
		bucket  = "test-cli-s3-cp"
		key     = "page.html"
		content = "Hello, CLI S3!"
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

	stdout := runCLI(t, "s3", "cp", file, "s3://"+bucket)

	out, err := client.GetObject(t.Context(), &s3.GetObjectInput{Bucket: aws.String(bucket), Key: aws.String(key)})
	if err != nil {
		t.Fatalf("get uploaded object: %v", err)
	}
	defer func() { _ = out.Body.Close() }()

	body, err := io.ReadAll(out.Body)
	if err != nil {
		t.Fatalf("read uploaded object: %v", err)
	}

	golden.New(t).Assert(t.Name(), map[string]string{
		"Output":      strings.ReplaceAll(string(stdout), file, key),
		"ContentType": aws.ToString(out.ContentType),
		"Body":        string(body),
	})
}
