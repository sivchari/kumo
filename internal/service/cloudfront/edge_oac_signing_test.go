package cloudfront

import "testing"

const signingLambdaOrigin = "abc123.lambda-url.us-east-1.on.aws"

// TestLambdaURLRegion — the edge scopes its signature to the region in the
// function URL, and to AWS_DEFAULT_REGION for a local one.
func TestLambdaURLRegion(t *testing.T) {
	t.Setenv("AWS_DEFAULT_REGION", "")

	for domain, want := range map[string]string{
		"abc123.lambda-url.ap-northeast-1.on.aws": "ap-northeast-1",
		testLambdaURLLocal:                        defaultSigningRegion,
		"abc123.lambda-url.localhost:4566":        defaultSigningRegion,
	} {
		if got := lambdaURLRegion(domain); got != want {
			t.Errorf("lambdaURLRegion(%q) = %q, want %q", domain, got, want)
		}
	}

	t.Setenv("AWS_DEFAULT_REGION", "eu-west-1")

	if got := lambdaURLRegion(testLambdaURLLocal); got != "eu-west-1" {
		t.Errorf("localhost host must follow AWS_DEFAULT_REGION, got %q", got)
	}
}
