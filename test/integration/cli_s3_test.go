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

func TestCLI_S3API_BucketConfiguration(t *testing.T) {
	const bucket = "test-cli-s3api-config"

	client := newS3Client(t)
	g := golden.New(t, golden.WithIgnoreFields("ResultMetadata"))

	runCLI(t, "s3", "mb", "s3://"+bucket)
	t.Cleanup(func() {
		_, _ = client.DeleteBucket(context.Background(), &s3.DeleteBucketInput{Bucket: aws.String(bucket)})
	})

	runCLI(t, "s3api", "put-bucket-notification-configuration", "--bucket", bucket, "--notification-configuration",
		`{"EventBridgeConfiguration":{},"QueueConfigurations":[{"Id":"uploads",
			"QueueArn":"arn:aws:sqs:us-east-1:000000000000:test-cli-s3api-config","Events":["s3:ObjectCreated:*"],
			"Filter":{"Key":{"FilterRules":[{"Name":"prefix","Value":"uploads/"}]}}}]}`)

	notification, err := client.GetBucketNotificationConfiguration(t.Context(), &s3.GetBucketNotificationConfigurationInput{
		Bucket: aws.String(bucket),
	})
	if err != nil {
		t.Fatalf("get notification configuration: %v", err)
	}

	g.Assert(t.Name()+"_notification", notification)

	runCLI(t, "s3api", "put-bucket-cors", "--bucket", bucket, "--cors-configuration",
		`{"CORSRules":[{"ID":"assets","AllowedHeaders":["*"],"AllowedMethods":["GET"],"AllowedOrigins":["*"],"ExposeHeaders":["ETag"],"MaxAgeSeconds":60}]}`)

	_, stderr, err := runCLIExpectError(t, "s3api", "put-bucket-cors", "--bucket", bucket, "--cors-configuration",
		`{"CORSRules":[{"AllowedMethods":["PUT"],"AllowedOrigins":["*"],"MaxAgeSecond":60}]}`)
	if err == nil || !strings.Contains(string(stderr), `unknown field "MaxAgeSecond"`) {
		t.Errorf("put-bucket-cors with an unknown field = %v, stderr %q; want an unknown field error", err, stderr)
	}

	// The refused configuration has not replaced the one before it.
	cors, err := client.GetBucketCors(t.Context(), &s3.GetBucketCorsInput{Bucket: aws.String(bucket)})
	if err != nil {
		t.Fatalf("get CORS configuration: %v", err)
	}

	g.Assert(t.Name()+"_cors", cors)
}
