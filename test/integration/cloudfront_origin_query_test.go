//go:build integration

package integration

import (
	"net/http"
	"testing"

	cloudfronttypes "github.com/aws/aws-sdk-go-v2/service/cloudfront/types"
)

// A viewer's query string that the cache behavior does not forward stays at the
// edge, so that it cannot select an S3 sub-resource of the origin's object.
func TestCloudFront_EdgeKeepsUnforwardedQueryFromS3Origin(t *testing.T) {
	_, distID := createCustomErrorDistribution(t, newCustomErrorBucket(t), &cloudfronttypes.DefaultCacheBehavior{})

	resp, body := callEdgePath(t, http.MethodGet, distID, "/index.html?location=tokyo", http.NoBody, "")
	if resp.StatusCode != http.StatusOK || string(body) != "<h1>home</h1>" {
		t.Errorf("GET /index.html?location=tokyo = %d %q, want the object", resp.StatusCode, body)
	}
}
