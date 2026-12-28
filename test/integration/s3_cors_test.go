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

// A browser gets CORS headers only from a rule that allows its origin and
// method, both in the preflight and in the request itself.
func TestS3_CORS(t *testing.T) {
	client := newS3Client(t)
	ctx := t.Context()
	bucket := aws.String("cors-test-bucket")
	origin := "http://localhost:3200"

	if _, err := client.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: bucket}); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteObject(context.Background(), &s3.DeleteObjectInput{Bucket: bucket, Key: aws.String("test.txt")})
		_, _ = client.DeleteBucket(context.Background(), &s3.DeleteBucketInput{Bucket: bucket})
	})

	if _, err := client.PutBucketCors(ctx, &s3.PutBucketCorsInput{
		Bucket: bucket,
		CORSConfiguration: &types.CORSConfiguration{CORSRules: []types.CORSRule{
			{
				AllowedOrigins: []string{origin}, AllowedMethods: []string{"GET", "POST"}, AllowedHeaders: []string{"*"},
				ExposeHeaders: []string{"ETag"}, MaxAgeSeconds: aws.Int32(300),
			},
			{AllowedOrigins: []string{"*"}, AllowedMethods: []string{"PUT"}},
		}},
	}); err != nil {
		t.Fatalf("PutBucketCors: %v", err)
	}

	if _, err := client.PutObject(ctx, &s3.PutObjectInput{Bucket: bucket, Key: aws.String("test.txt"), Body: strings.NewReader("hello")}); err != nil {
		t.Fatal(err)
	}

	// request sends method as a browser on from would, preflighting asked if
	// it is set, and returns the response headers.
	request := func(method, from, asked string) http.Header {
		t.Helper()

		req, err := http.NewRequestWithContext(ctx, method, testEndpoint()+"/cors-test-bucket/test.txt", http.NoBody)
		if err != nil {
			t.Fatal(err)
		}

		if from != "" {
			req.Header.Set("Origin", from)
		}

		if asked != "" {
			req.Header.Set("Access-Control-Request-Method", asked)
		}

		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}

		_ = resp.Body.Close()

		return resp.Header
	}

	for _, method := range []string{http.MethodGet, http.MethodOptions} {
		asked := ""
		if method == http.MethodOptions {
			asked = http.MethodPost
		}

		got := request(method, origin, asked)
		if got.Get("Access-Control-Allow-Origin") != origin || got.Get("Access-Control-Expose-Headers") != "ETag" ||
			got.Get("Access-Control-Max-Age") != "300" || !strings.Contains(got.Get("Access-Control-Allow-Methods"), "POST") {
			t.Errorf("%s from the allowed origin: headers %v", method, got)
		}
	}

	if got := request(http.MethodOptions, "http://other.example.com", http.MethodPut); got.Get("Access-Control-Allow-Origin") == "" {
		t.Error("PUT is not allowed from any origin by the wildcard rule")
	}

	for name, headers := range map[string]http.Header{
		"another origin":               request(http.MethodGet, "http://evil.example.com", ""),
		"no origin":                    request(http.MethodGet, "", ""),
		"a preflighted method refused": request(http.MethodOptions, origin, http.MethodDelete),
	} {
		if got := headers.Get("Access-Control-Allow-Origin"); got != "" {
			t.Errorf("%s: Access-Control-Allow-Origin = %q, want none", name, got)
		}
	}
}
