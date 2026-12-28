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

// putChunked uploads "hello" to url in aws-chunked framing, as an SDK that
// streams its payload does, and returns the ETag of the response.
func putChunked(t *testing.T, url string) string {
	t.Helper()

	body := "3;chunk-signature=abc\r\nhel\r\n2;chunk-signature=def\r\nlo\r\n0;chunk-signature=012\r\n\r\n"

	req, err := http.NewRequestWithContext(t.Context(), http.MethodPut, url, strings.NewReader(body))
	if err != nil {
		t.Fatalf("failed to create request: %v", err)
	}

	req.Header.Set("Content-Encoding", "aws-chunked")
	req.Header.Set("X-Amz-Content-Sha256", "STREAMING-AWS4-HMAC-SHA256-PAYLOAD")
	req.Header.Set("X-Amz-Decoded-Content-Length", "5")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("failed to upload: %v", err)
	}

	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("upload returned %s", resp.Status)
	}

	return resp.Header.Get("ETag")
}

func TestS3_AwsChunkedUpload(t *testing.T) {
	client := newS3Client(t)
	ctx := t.Context()
	bucket := newSystemMetadataBucket(t, client, "test-aws-chunked")
	g := golden.New(t, golden.WithIgnoreFields("ResultMetadata", "LastModified", "Body"))

	assertStored := func(key string) {
		t.Helper()

		got, err := client.GetObject(context.Background(), &s3.GetObjectInput{Bucket: aws.String(bucket), Key: aws.String(key)})
		if err != nil {
			t.Fatalf("failed to get %s: %v", key, err)
		}

		defer got.Body.Close()

		data, err := io.ReadAll(got.Body)
		if err != nil {
			t.Fatalf("failed to read %s: %v", key, err)
		}

		g.Assert(t.Name()+"_"+key, got)
		g.Assert(t.Name()+"_"+key+"_data", string(data))
	}

	putChunked(t, testEndpoint()+"/"+bucket+"/put")
	assertStored("put")

	created, err := client.CreateMultipartUpload(ctx, &s3.CreateMultipartUploadInput{Bucket: aws.String(bucket), Key: aws.String("parts")})
	if err != nil {
		t.Fatalf("failed to create multipart upload: %v", err)
	}

	etag := putChunked(t, testEndpoint()+"/"+bucket+"/parts?partNumber=1&uploadId="+aws.ToString(created.UploadId))

	_, err = client.CompleteMultipartUpload(ctx, &s3.CompleteMultipartUploadInput{
		Bucket:   aws.String(bucket),
		Key:      aws.String("parts"),
		UploadId: created.UploadId,
		MultipartUpload: &types.CompletedMultipartUpload{
			Parts: []types.CompletedPart{{ETag: aws.String(etag), PartNumber: aws.Int32(1)}},
		},
	})
	if err != nil {
		t.Fatalf("failed to complete multipart upload: %v", err)
	}

	assertStored("parts")
}
