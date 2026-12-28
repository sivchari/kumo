//go:build integration

package integration

import (
	"io"
	"net/http"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	cloudfronttypes "github.com/aws/aws-sdk-go-v2/service/cloudfront/types"
)

// echoPath answers with the method and the escaped path the origin got.
func echoPath(w http.ResponseWriter, r *http.Request, _ int) {
	_, _ = io.WriteString(w, r.Method+" "+r.URL.EscapedPath())
}

// edgeSend requests path from the distribution's edge without following a
// redirect, and returns the response and its body.
func edgeSend(t *testing.T, method, distID, path string, headers ...string) (*http.Response, string) {
	t.Helper()

	req, err := http.NewRequestWithContext(t.Context(), method, kumoEndpoint+"/kumo/cdn/"+distID+path, http.NoBody)
	if err != nil {
		t.Fatalf("build edge request: %v", err)
	}

	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}

	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("edge request: %v", err)
	}

	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read edge response: %v", err)
	}

	return resp, string(body)
}

// createEdgeSettings creates a distribution over an origin that echoes the
// request, after change has set it up.
func createEdgeSettings(t *testing.T, change func(*cloudfronttypes.DistributionConfig)) (*edgeOrigin, string) {
	t.Helper()

	origin := newEdgeOrigin(t, echoPath)
	config := minimalDistributionConfig(t, origin.url)
	change(config)
	created := createConfiguredDistribution(t, newCloudFrontClient(t), config)

	return origin, aws.ToString(created.Distribution.Id)
}

func TestCloudFront_EdgeKeepsPathEncoding(t *testing.T) {
	_, distID := createEdgeSettings(t, func(*cloudfronttypes.DistributionConfig) {})

	if resp, body := edgeSend(t, http.MethodGet, distID, "/what%3F%23.txt"); body != "GET /what%3F%23.txt" {
		t.Errorf("encoded path: %d %q", resp.StatusCode, body)
	}
}

// kumo serves viewers over plain HTTP, so match-viewer reaches an HTTP origin.
func TestCloudFront_EdgeMatchViewerUsesViewerProtocol(t *testing.T) {
	_, distID := createEdgeSettings(t, func(c *cloudfronttypes.DistributionConfig) {
		c.Origins.Items[0].CustomOriginConfig.OriginProtocolPolicy = cloudfronttypes.OriginProtocolPolicyMatchViewer
	})

	if resp, body := edgeSend(t, http.MethodGet, distID, "/a"); body != "GET /a" {
		t.Errorf("match-viewer: %d %q", resp.StatusCode, body)
	}
}

func TestCloudFront_EdgeServesDottedBucketOrigin(t *testing.T) {
	bucket := createEdgeTestBucket(t, "test-cf.dotted.example-", "a.txt")

	_, distID := createEdgeSettings(t, func(c *cloudfronttypes.DistributionConfig) {
		c.Origins.Items[0] = cloudfronttypes.Origin{
			Id:             aws.String("origin"),
			DomainName:     aws.String(bucket + ".s3.us-east-1.amazonaws.com"),
			S3OriginConfig: &cloudfronttypes.S3OriginConfig{OriginAccessIdentity: aws.String("")},
		}
	})

	if resp, body := edgeSend(t, http.MethodGet, distID, "/a.txt"); body != edgeObjectBody {
		t.Errorf("dotted bucket: %d %q", resp.StatusCode, body)
	}
}
