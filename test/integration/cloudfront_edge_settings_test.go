//go:build integration

package integration

import (
	"net/http"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudfront"
	cloudfronttypes "github.com/aws/aws-sdk-go-v2/service/cloudfront/types"
)

// allMethods allows every method; a behavior without AllowedMethods allows GET
// and HEAD.
func allMethods() *cloudfronttypes.AllowedMethods {
	return &cloudfronttypes.AllowedMethods{
		Quantity: aws.Int32(7),
		Items:    []cloudfronttypes.Method{"GET", "HEAD", "OPTIONS", "PUT", "PATCH", "POST", "DELETE"},
	}
}

func TestCloudFront_EdgeRefusesDisabledDistribution(t *testing.T) {
	origin, distID := createEdgeSettings(t, func(c *cloudfronttypes.DistributionConfig) { c.Enabled = aws.Bool(false) })

	resp, _ := edgeSend(t, http.MethodGet, distID, "/a")
	if resp.StatusCode != http.StatusForbidden || origin.requests("/a") != 0 {
		t.Errorf("disabled distribution: %d after %d origin requests", resp.StatusCode, origin.requests("/a"))
	}
}

func TestCloudFront_EdgeAllowsOnlyConfiguredMethods(t *testing.T) {
	origin, distID := createEdgeSettings(t, func(*cloudfronttypes.DistributionConfig) {})

	resp, _ := edgeSend(t, http.MethodPost, distID, "/a")
	if resp.StatusCode != http.StatusForbidden || origin.requests("/a") != 0 {
		t.Errorf("POST to a GET and HEAD behavior: %d after %d origin requests", resp.StatusCode, origin.requests("/a"))
	}

	_, distID = createEdgeSettings(t, func(c *cloudfronttypes.DistributionConfig) {
		c.DefaultCacheBehavior.AllowedMethods = allMethods()
	})

	for _, method := range []string{http.MethodPost, http.MethodOptions} {
		if resp, body := edgeSend(t, method, distID, "/a"); resp.StatusCode != http.StatusOK || body != method+" /a" {
			t.Errorf("%s to a behavior that allows it: %d %q", method, resp.StatusCode, body)
		}
	}
}

// kumo serves plain HTTP, so a viewer counts as using HTTP only when it says
// so in X-Forwarded-Proto.
func TestCloudFront_EdgeViewerProtocolPolicy(t *testing.T) {
	tests := []struct {
		policy cloudfronttypes.ViewerProtocolPolicy
		proto  string
		want   int
	}{
		{cloudfronttypes.ViewerProtocolPolicyRedirectToHttps, "http", http.StatusMovedPermanently},
		{cloudfronttypes.ViewerProtocolPolicyRedirectToHttps, "https", http.StatusOK},
		{cloudfronttypes.ViewerProtocolPolicyRedirectToHttps, "", http.StatusOK},
		{cloudfronttypes.ViewerProtocolPolicyHttpsOnly, "http", http.StatusForbidden},
		{cloudfronttypes.ViewerProtocolPolicyHttpsOnly, "", http.StatusOK},
		{cloudfronttypes.ViewerProtocolPolicyAllowAll, "http", http.StatusOK},
	}

	for _, tt := range tests {
		_, distID := createEdgeSettings(t, func(c *cloudfronttypes.DistributionConfig) { c.DefaultCacheBehavior.ViewerProtocolPolicy = tt.policy })

		var headers []string
		if tt.proto != "" {
			headers = []string{"X-Forwarded-Proto", tt.proto}
		}

		resp, _ := edgeSend(t, http.MethodGet, distID, "/a?x=1", headers...)
		if resp.StatusCode != tt.want {
			t.Errorf("%s with X-Forwarded-Proto %q: %d, want %d", tt.policy, tt.proto, resp.StatusCode, tt.want)
		}

		if location := resp.Header.Get("Location"); tt.want == http.StatusMovedPermanently && location != "https://"+resp.Request.Host+"/kumo/cdn/"+distID+"/a?x=1" {
			t.Errorf("Location = %q", location)
		}
	}
}

func TestCloudFront_EdgeDefaultRootObject(t *testing.T) {
	origin := newEdgeOrigin(t, numbered)
	config := minimalDistributionConfig(t, origin.url)
	config.DefaultRootObject = aws.String("index.html")
	config.DefaultCacheBehavior.CachePolicyId = aws.String(managedCachingOptimizedID)
	client := newCloudFrontClient(t)
	created := createConfiguredDistribution(t, client, config)
	distID := aws.ToString(created.Distribution.Id)

	if _, body := edgeGet(t, distID, "/"); body != "1" || origin.requests("/index.html") != 1 {
		t.Fatalf("root: body %q after %d requests for /index.html", body, origin.requests("/index.html"))
	}

	if _, err := client.CreateInvalidation(t.Context(), &cloudfront.CreateInvalidationInput{
		DistributionId: created.Distribution.Id,
		InvalidationBatch: &cloudfronttypes.InvalidationBatch{
			CallerReference: aws.String(uniqueName("root")),
			Paths:           &cloudfronttypes.Paths{Quantity: aws.Int32(1), Items: []string{"/index.html"}},
		},
	}); err != nil {
		t.Fatalf("CreateInvalidation: %v", err)
	}

	if _, body := edgeGet(t, distID, "/"); body != "2" {
		t.Errorf("root after invalidating /index.html: body %q, want the second fetch", body)
	}
}
