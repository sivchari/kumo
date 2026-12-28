//go:build integration

package integration

import (
	"context"
	"encoding/xml"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/sivchari/golden"
)

// chunkedHello is "hello" in aws-chunked framing.
const chunkedHello = "3;chunk-signature=abc\r\nhel\r\n2;chunk-signature=def\r\nlo\r\n0;chunk-signature=012\r\n\r\n"

// sendChunked uploads body to url as an SDK that streams its payload does,
// announcing length as the length of the data.
func sendChunked(t *testing.T, url, body, length string) *http.Response {
	t.Helper()

	req, err := http.NewRequestWithContext(t.Context(), http.MethodPut, url, strings.NewReader(body))
	if err != nil {
		t.Fatalf("failed to create request: %v", err)
	}

	req.Header.Set("Content-Encoding", "aws-chunked")
	req.Header.Set("X-Amz-Content-Sha256", "STREAMING-AWS4-HMAC-SHA256-PAYLOAD")
	req.Header.Set("X-Amz-Decoded-Content-Length", length)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("failed to upload: %v", err)
	}

	return resp
}

// putChunked uploads "hello" to url and returns the ETag of the response.
func putChunked(t *testing.T, url string) string {
	t.Helper()

	resp := sendChunked(t, url, chunkedHello, "5")
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("upload returned %s", resp.Status)
	}

	return resp.Header.Get("ETag")
}

// PutObject and UploadPart store the data of a framed body, not the framing,
// and the object does not report the framing as its Content-Encoding.
func TestS3_AwsChunkedUpload(t *testing.T) {
	client := newS3Client(t)
	ctx := t.Context()
	bucket := newSystemMetadataBucket(t, client, "test-aws-chunked")

	stored := func(key string) string {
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

		return string(data)
	}

	putChunked(t, testEndpoint()+"/"+bucket+"/put")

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

	head, err := client.HeadObject(ctx, &s3.HeadObjectInput{Bucket: aws.String(bucket), Key: aws.String("put")})
	if err != nil {
		t.Fatalf("failed to head object: %v", err)
	}

	golden.New(t).Assert(t.Name(), map[string]string{
		"put": stored("put"), "parts": stored("parts"), "put_encoding": aws.ToString(head.ContentEncoding),
	})
}

// A body that is cut off, or shorter than announced, is refused and not stored.
func TestS3_AwsChunkedUpload_Incomplete(t *testing.T) {
	client := newS3Client(t)
	ctx := t.Context()
	bucket := newSystemMetadataBucket(t, client, "test-aws-chunked-incomplete")

	refusals := make(map[string]any)

	for name, upload := range map[string]struct{ body, length string }{
		"cut_off":                {body: "5\r\nhel", length: "5"},
		"shorter_than_announced": {body: chunkedHello, length: "6"},
	} {
		resp := sendChunked(t, testEndpoint()+"/"+bucket+"/"+name, upload.body, upload.length)

		var body s3ErrorBody
		if err := xml.NewDecoder(resp.Body).Decode(&body); err != nil {
			t.Fatalf("%s: failed to decode the error: %v", name, err)
		}

		_ = resp.Body.Close()

		refusals[name] = map[string]any{"status": resp.StatusCode, "code": body.Code}
	}

	listed, err := client.ListObjectsV2(ctx, &s3.ListObjectsV2Input{Bucket: aws.String(bucket)})
	if err != nil {
		t.Fatalf("failed to list objects: %v", err)
	}

	refusals["stored"] = aws.ToInt32(listed.KeyCount)

	golden.New(t).Assert(t.Name(), refusals)
}
