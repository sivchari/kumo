package cloudfront

import "testing"

const testLambdaURLLocal = "abc123.lambda-url.localhost"

// TestKumoHostedOrigin — only Lambda function URL and execute-api host names
// are sent to kumo itself; a look-alike custom origin stays remote.
func TestKumoHostedOrigin(t *testing.T) {
	t.Parallel()

	for host, want := range map[string]bool{
		"ABC123.Lambda-URL.us-east-1.on.aws:443": true,
		testLambdaURLLocal + ":4566":             true,
		"api123.execute-api.localhost":           true,
		"app.lambda-url.example.com":             false,
		"api.execute-api.example.com":            false,
		"a.b.lambda-url.us-east-1.on.aws":        false,
	} {
		if got := kumoHostedOrigin(host); got != want {
			t.Errorf("kumoHostedOrigin(%q) = %v, want %v", host, got, want)
		}
	}
}
