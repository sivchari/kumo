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

// newCORSBucket creates a bucket with the CORS rules, and removes it after the
// test.
func newCORSBucket(t *testing.T, bucket string, rules ...types.CORSRule) *s3.Client {
	t.Helper()

	client := newRequestBucket(t, bucket)

	if len(rules) == 0 {
		return client
	}

	if _, err := client.PutBucketCors(t.Context(), &s3.PutBucketCorsInput{
		Bucket: aws.String(bucket), CORSConfiguration: &types.CORSConfiguration{CORSRules: rules},
	}); err != nil {
		t.Fatalf("PutBucketCors: %v", err)
	}

	return client
}

// crossOrigin sends an unsigned request as a browser does, and returns the
// status and headers of the answer.
func crossOrigin(t *testing.T, method, path string, header map[string]string) (int, http.Header) {
	t.Helper()

	req, err := http.NewRequestWithContext(t.Context(), method, testEndpoint()+path, http.NoBody)
	if err != nil {
		t.Fatal(err)
	}

	for name, value := range header {
		req.Header.Set(name, value)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}

	_ = resp.Body.Close()

	return resp.StatusCode, resp.Header
}

// A preflight is answered from the rules of the bucket: refused where none
// allows the origin, the method and every header asked for.
func TestS3_CORS_Preflight(t *testing.T) {
	newCORSBucket(t, "cors-preflight", types.CORSRule{
		AllowedOrigins: []string{"http://*.example.com"},
		AllowedMethods: []string{"PUT"},
		AllowedHeaders: []string{"x-amz-*", "Content-Type"},
	})
	newCORSBucket(t, "cors-preflight-none")

	const asked = "content-type,x-amz-date"

	for _, tc := range []struct {
		name, path, origin, method, headers string
		status                              int
		allowed                             string
	}{
		{"wildcards", "/cors-preflight/key", "http://app.example.com", "PUT", asked, http.StatusOK, "http://app.example.com"},
		{"the bucket itself", "/cors-preflight", "http://app.example.com", "PUT", "", http.StatusOK, "http://app.example.com"},
		{"another origin", "/cors-preflight/key", "http://example.org", "PUT", "", http.StatusForbidden, ""},
		{"another method", "/cors-preflight/key", "http://app.example.com", "DELETE", "", http.StatusForbidden, ""},
		{"another header", "/cors-preflight/key", "http://app.example.com", "PUT", "authorization", http.StatusForbidden, ""},
		{"no rules", "/cors-preflight-none/key", "http://app.example.com", "PUT", "", http.StatusForbidden, ""},
		{"no bucket", "/cors-preflight-missing/key", "http://app.example.com", "PUT", "", http.StatusNotFound, ""},
		{"no origin", "/cors-preflight/key", "", "PUT", "", http.StatusBadRequest, ""},
	} {
		status, got := crossOrigin(t, http.MethodOptions, tc.path, map[string]string{
			"Origin": tc.origin, "Access-Control-Request-Method": tc.method, "Access-Control-Request-Headers": tc.headers,
		})

		if status != tc.status || got.Get("Access-Control-Allow-Origin") != tc.allowed {
			t.Errorf("%s: %d, Access-Control-Allow-Origin %q, want %d, %q",
				tc.name, status, got.Get("Access-Control-Allow-Origin"), tc.status, tc.allowed)
		}

		// The wildcard of a rule is not repeated to the browser.
		if tc.name == "wildcards" && got.Get("Access-Control-Allow-Headers") != "content-type, x-amz-date" {
			t.Errorf("Access-Control-Allow-Headers = %q, want the headers asked for", got.Get("Access-Control-Allow-Headers"))
		}
	}
}

// Every method of a bucket and of an object carries the headers of the rule
// that allows it.
func TestS3_CORS_EveryMethod(t *testing.T) {
	origin := "http://app.example.com"
	newCORSBucket(t, "cors-every-method", types.CORSRule{
		AllowedOrigins: []string{origin}, AllowedMethods: []string{"GET", "HEAD", "PUT", "POST", "DELETE"},
	})

	for _, tc := range []struct{ method, path string }{
		{http.MethodHead, "/cors-every-method"},
		{http.MethodGet, "/cors-every-method?list-type=2"},
		{http.MethodHead, "/cors-every-method/key"},
		{http.MethodDelete, "/cors-every-method/key"},
		{http.MethodPost, "/cors-every-method/key?uploads"},
	} {
		if _, got := crossOrigin(t, tc.method, tc.path, map[string]string{"Origin": origin}); got.Get("Access-Control-Allow-Origin") != origin {
			t.Errorf("%s %s: Access-Control-Allow-Origin = %q, want %q", tc.method, tc.path, got.Get("Access-Control-Allow-Origin"), origin)
		}
	}
}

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
