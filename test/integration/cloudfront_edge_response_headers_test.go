//go:build integration

package integration

import (
	"net/http"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	cloudfronttypes "github.com/aws/aws-sdk-go-v2/service/cloudfront/types"
)

// headersOrigin answers with headers for a policy to replace, keep or remove.
func headersOrigin(w http.ResponseWriter, _ *http.Request, _ int) {
	w.Header().Set("Cache-Control", "max-age=60")
	w.Header().Set("X-Replaced", "origin")
	w.Header().Set("X-Kept", "origin")
	w.Header().Set("X-Removed", "origin")
}

// createPolicyDistribution creates a cached distribution over headersOrigin
// whose behavior has the response headers policy and allows every method.
func createPolicyDistribution(t *testing.T, policyID string) string {
	t.Helper()

	origin := newEdgeOrigin(t, headersOrigin)
	config := minimalDistributionConfig(t, origin.url)
	config.DefaultCacheBehavior.CachePolicyId = aws.String(managedCachingOptimizedID)
	config.DefaultCacheBehavior.AllowedMethods = allMethods()
	config.DefaultCacheBehavior.ResponseHeadersPolicyId = aws.String(policyID)

	return aws.ToString(createConfiguredDistribution(t, newCloudFrontClient(t), config).Distribution.Id)
}

func assertHeaders(t *testing.T, got http.Header, want map[string]string) {
	t.Helper()

	for name, value := range want {
		if got.Get(name) != value {
			t.Errorf("%s = %q, want %q", name, got.Get(name), value)
		}
	}
}

func TestCloudFront_EdgeAppliesResponseHeadersPolicy(t *testing.T) {
	config := responseHeadersPolicyConfig(uniqueName("test-cf-edge-headers"))
	config.CorsConfig = nil
	config.CustomHeadersConfig = &cloudfronttypes.ResponseHeadersPolicyCustomHeadersConfig{Quantity: aws.Int32(2), Items: []cloudfronttypes.ResponseHeadersPolicyCustomHeader{
		{Header: aws.String("X-Replaced"), Value: aws.String("policy"), Override: aws.Bool(true)},
		{Header: aws.String("X-Kept"), Value: aws.String("policy"), Override: aws.Bool(false)},
	}}
	config.RemoveHeadersConfig = &cloudfronttypes.ResponseHeadersPolicyRemoveHeadersConfig{Quantity: aws.Int32(1), Items: []cloudfronttypes.ResponseHeadersPolicyRemoveHeader{{Header: aws.String("X-Removed")}}}
	policy := createResponseHeadersPolicy(t, newCloudFrontClient(t), config)
	distID := createPolicyDistribution(t, aws.ToString(policy.ResponseHeadersPolicy.Id))

	for _, cache := range []string{"Miss from kumo", "Hit from kumo"} {
		resp, _ := edgeGet(t, distID, "/a")
		assertHeaders(t, resp.Header, map[string]string{
			"X-Cache":                   cache,
			"X-Replaced":                "policy",
			"X-Kept":                    "origin",
			"X-Removed":                 "",
			"X-Frame-Options":           "SAMEORIGIN",
			"X-Content-Type-Options":    "nosniff",
			"Content-Security-Policy":   "default-src 'self'",
			"Strict-Transport-Security": "max-age=31536000; includeSubDomains",
			"X-Xss-Protection":          "1; report=https://www.example.com/xss",
		})
	}
}

// The managed policy with preflight adds Allow-Origin to a CORS request and
// the allowed methods to its preflight, and nothing to other requests.
func TestCloudFront_EdgeAppliesCORSOfResponseHeadersPolicy(t *testing.T) {
	distID := createPolicyDistribution(t, "5cc3b908-e619-4b99-88e5-2cf7f45965bd")

	resp, _ := edgeGet(t, distID, "/a")
	assertHeaders(t, resp.Header, map[string]string{"Access-Control-Allow-Origin": ""})

	resp, _ = edgeGet(t, distID, "/a", "Origin", "https://app.example.com")
	assertHeaders(t, resp.Header, map[string]string{"Access-Control-Allow-Origin": "*", "Access-Control-Allow-Methods": ""})

	resp, _ = edgeSend(t, http.MethodOptions, distID, "/a", "Origin", "https://app.example.com", "Access-Control-Request-Method", "PUT")
	assertHeaders(t, resp.Header, map[string]string{
		"Access-Control-Allow-Origin":  "*",
		"Access-Control-Allow-Methods": "DELETE, GET, HEAD, OPTIONS, PATCH, POST, PUT",
	})
}
