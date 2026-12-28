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
)

// sendS3 sends an unsigned request, for what no SDK operation sends, and returns
// the status with the error code or the body of the answer.
func sendS3(t *testing.T, method, target, body string) (int, string) {
	t.Helper()

	req, err := http.NewRequestWithContext(t.Context(), method, testEndpoint()+target, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}

	if method == http.MethodPost {
		req.Header.Set("Content-Type", "multipart/form-data; boundary=b")
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}

	defer resp.Body.Close()

	answer, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}

	var s3Error struct {
		Code string `xml:"Code"`
	}

	if xml.Unmarshal(answer, &s3Error) == nil && s3Error.Code != "" {
		return resp.StatusCode, s3Error.Code
	}

	return resp.StatusCode, string(answer)
}

// newSubresourceBucket creates a bucket holding the object "survivor".
func newSubresourceBucket(t *testing.T, client *s3.Client, bucket string) {
	t.Helper()

	if _, err := client.CreateBucket(t.Context(), &s3.CreateBucketInput{Bucket: aws.String(bucket)}); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { cleanupBucketVersions(t, client, bucket) })

	if _, err := client.PutObject(t.Context(), &s3.PutObjectInput{
		Bucket: aws.String(bucket), Key: aws.String("survivor"), Body: strings.NewReader("original"),
	}); err != nil {
		t.Fatal(err)
	}
}

// A request for a sub-resource kumo does not serve, or a write with a parameter
// it does not know, never reads, overwrites or deletes what its path names.
func TestS3_Subresources_DoNotActOnBucketOrObject(t *testing.T) {
	client := newS3Client(t)
	ctx := t.Context()

	newSubresourceBucket(t, client, "test-subresources")

	empty := aws.String("test-subresources-empty")
	if _, err := client.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: empty}); err != nil {
		t.Fatal(err)
	}

	missing := aws.String("test-subresources-missing")

	t.Cleanup(func() {
		_, _ = client.DeleteBucket(context.Background(), &s3.DeleteBucketInput{Bucket: empty})
		_, _ = client.DeleteBucket(context.Background(), &s3.DeleteBucketInput{Bucket: missing})
	})

	const (
		object     = "/test-subresources/survivor"
		lacking    = "NotImplemented"
		notAllowed = "MethodNotAllowed"
		badRequest = "InvalidArgument"
	)

	for _, tc := range []struct {
		method, target string
		status         int
		code           string
	}{
		{http.MethodDelete, "/test-subresources-empty?versioning", http.StatusMethodNotAllowed, notAllowed},
		{http.MethodPut, "/test-subresources-missing?requestPayment", http.StatusNotImplemented, lacking},
		{http.MethodGet, "/test-subresources?analytics", http.StatusNotImplemented, lacking},
		{http.MethodPost, "/test-subresources?versioning", http.StatusMethodNotAllowed, notAllowed},
		{http.MethodHead, "/test-subresources?acl", http.StatusNotImplemented, ""},
		{http.MethodDelete, object + "?acl", http.StatusMethodNotAllowed, notAllowed},
		{http.MethodDelete, object + "?uploadId=", http.StatusBadRequest, badRequest},
		{http.MethodDelete, "/test-subresources-empty?versioning;x", http.StatusBadRequest, "InvalidURI"},
		{http.MethodDelete, "/test-subresources-empty?list-type=2", http.StatusMethodNotAllowed, notAllowed},
		{http.MethodPut, object + "?legal-hold", http.StatusNotImplemented, lacking},
		{http.MethodPut, object + "?partNumber=1", http.StatusBadRequest, badRequest},
		{http.MethodGet, object + "?attributes", http.StatusNotImplemented, lacking},
		{http.MethodHead, object + "?retention", http.StatusNotImplemented, ""},
		{http.MethodPost, object + "?select&select-type=2", http.StatusNotImplemented, lacking},
	} {
		if status, code := sendS3(t, tc.method, tc.target, "not the object"); status != tc.status || code != tc.code {
			t.Errorf("%s %s = %d %q, want %d %q", tc.method, tc.target, status, code, tc.status, tc.code)
		}
	}

	if _, body := sendS3(t, http.MethodGet, object, ""); body != "original" {
		t.Errorf("object = %q, want it untouched", body)
	}

	if _, err := client.HeadBucket(ctx, &s3.HeadBucketInput{Bucket: empty}); err != nil {
		t.Errorf("empty bucket is gone: %v", err)
	}

	if _, err := client.HeadBucket(ctx, &s3.HeadBucketInput{Bucket: missing}); err == nil {
		t.Error("a sub-resource request created a bucket")
	}
}

// A parameter that names no sub-resource does not get a request refused: the
// headers a presigned URL carries in its query, a caller's own signed one, or a
// cache buster. A read also ignores a pair that does not parse.
func TestS3_Subresources_OtherParametersAreIgnored(t *testing.T) {
	newSubresourceBucket(t, newS3Client(t), "test-request-parameters")

	const (
		object = "/test-request-parameters/survivor"
		// A presigned URL as the SDK for JavaScript v2 builds it.
		signed = "?AWSAccessKeyId=test&Signature=sig&Expires=4102444800&Content-Disposition=attachment" +
			"&Cache-Control=max-age%3D60&Content-Encoding=identity&custom=1"
	)

	for _, tc := range []struct {
		method, target string
		status         int
		answer         string
	}{
		{http.MethodGet, object + "?v=2", http.StatusOK, "original"},
		{http.MethodGet, object + "?v=100%", http.StatusOK, "original"},
		{http.MethodPut, object + signed, http.StatusOK, ""},
		{http.MethodDelete, object + signed, http.StatusNoContent, ""},
	} {
		if status, answer := sendS3(t, tc.method, tc.target, "replaced"); status != tc.status || answer != tc.answer {
			t.Errorf("%s %s = %d %q, want %d %q", tc.method, tc.target, status, answer, tc.status, tc.answer)
		}
	}
}
