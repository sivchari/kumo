//go:build integration

package integration

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudfront"
	cloudfronttypes "github.com/aws/aws-sdk-go-v2/service/cloudfront/types"
)

// edgeOrigin is a local origin that counts, per path, the requests that reach
// it.
type edgeOrigin struct {
	url string

	mu   sync.Mutex
	hits map[string]int
}

// newEdgeOrigin serves handle, telling it how many requests for the path have
// arrived, this one included.
func newEdgeOrigin(t *testing.T, handle func(w http.ResponseWriter, r *http.Request, hit int)) *edgeOrigin {
	t.Helper()

	origin := &edgeOrigin{hits: map[string]int{}}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin.mu.Lock()
		origin.hits[r.URL.Path]++
		hit := origin.hits[r.URL.Path]
		origin.mu.Unlock()

		handle(w, r, hit)
	}))
	t.Cleanup(server.Close)

	origin.url = server.URL

	return origin
}

// createEdgeDistribution creates a distribution over originURL. A behavior
// without a cache policy caches for an hour and forwards nothing into the key.
func createEdgeDistribution(t *testing.T, originURL, cachePolicyID string) string {
	t.Helper()

	behavior := &cloudfronttypes.DefaultCacheBehavior{
		TargetOriginId:       aws.String("origin"),
		ViewerProtocolPolicy: cloudfronttypes.ViewerProtocolPolicyAllowAll,
	}

	if cachePolicyID != "" {
		behavior.CachePolicyId = aws.String(cachePolicyID)
	} else {
		behavior.ForwardedValues = &cloudfronttypes.ForwardedValues{
			QueryString: aws.Bool(false),
			Cookies:     &cloudfronttypes.CookiePreference{Forward: cloudfronttypes.ItemSelectionNone},
		}
		behavior.MinTTL = aws.Int64(0)
		behavior.DefaultTTL = aws.Int64(3600)
		behavior.MaxTTL = aws.Int64(86400)
	}

	client := newCloudFrontClient(t)

	created, err := client.CreateDistribution(t.Context(), &cloudfront.CreateDistributionInput{DistributionConfig: &cloudfronttypes.DistributionConfig{
		CallerReference:      aws.String(uniqueName("test-cf-edge-cache")),
		Comment:              aws.String("edge cache over a local origin"),
		Enabled:              aws.Bool(true),
		Origins:              &cloudfronttypes.Origins{Quantity: aws.Int32(1), Items: []cloudfronttypes.Origin{localOrigin(t, "origin", originURL)}},
		DefaultCacheBehavior: behavior,
	}})
	if err != nil {
		t.Fatalf("CreateDistribution: %v", err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteDistribution(context.Background(), &cloudfront.DeleteDistributionInput{Id: created.Distribution.Id, IfMatch: created.ETag})
	})

	return aws.ToString(created.Distribution.Id)
}

// numbered answers every request with the number of requests for its path, so
// a body tells which request filled the cache.
func numbered(w http.ResponseWriter, _ *http.Request, hit int) {
	_, _ = io.WriteString(w, strconv.Itoa(hit))
}

// edgeGet requests path from the distribution's edge with the given headers,
// as name and value pairs.
func edgeGet(t *testing.T, distID, path string, headers ...string) (*http.Response, string) {
	t.Helper()

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, kumoEndpoint+"/kumo/cdn/"+distID+path, http.NoBody)
	if err != nil {
		t.Fatalf("build edge request: %v", err)
	}

	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}

	resp, err := http.DefaultClient.Do(req)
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

// TestCloudFront_EdgeDoesNotCachePartialOrNotModified — a 206 or 304 answers
// one viewer's Range or If-None-Match, so the next viewer still gets the
// object.
func TestCloudFront_EdgeDoesNotCachePartialOrNotModified(t *testing.T) {
	t.Parallel()

	const object = "0123456789"

	origin := newEdgeOrigin(t, func(w http.ResponseWriter, r *http.Request, _ int) {
		w.Header().Set("ETag", `"v1"`)
		http.ServeContent(w, r, "object.txt", time.Time{}, strings.NewReader(object))
	})
	distID := createEdgeDistribution(t, origin.url, "")

	for _, tc := range []struct {
		path, header, value string
		status              int
	}{
		{path: "/ranged.txt", header: "Range", value: "bytes=0-3", status: http.StatusPartialContent},
		{path: "/conditional.txt", header: "If-None-Match", value: `"v1"`, status: http.StatusNotModified},
	} {
		if resp, body := edgeGet(t, distID, tc.path, tc.header, tc.value); resp.StatusCode != tc.status {
			t.Errorf("%s with %s: got %d %q, want %d", tc.path, tc.header, resp.StatusCode, body, tc.status)
		}

		if resp, body := edgeGet(t, distID, tc.path); resp.StatusCode != http.StatusOK || body != object {
			t.Errorf("%s after the %s request: got %d %q, want 200 %q", tc.path, tc.header, resp.StatusCode, body, object)
		}
	}
}

// TestCloudFront_EdgeIgnoresViewerCacheControl — "CloudFront ignores those
// header fields in viewer requests", so a viewer cannot reach past the cache.
func TestCloudFront_EdgeIgnoresViewerCacheControl(t *testing.T) {
	t.Parallel()

	origin := newEdgeOrigin(t, numbered)
	distID := createEdgeDistribution(t, origin.url, "")

	edgeGet(t, distID, "/object")

	for _, directive := range []string{"no-cache", "no-store", "max-age=0", "min-fresh=999999"} {
		if _, body := edgeGet(t, distID, "/object", "Cache-Control", directive); body != "1" {
			t.Errorf("%s: got answer %q, want the cached %q", directive, body, "1")
		}
	}

	if resp, body := edgeGet(t, distID, "/uncached", "Cache-Control", "only-if-cached"); resp.StatusCode != http.StatusOK || body != "1" {
		t.Errorf("only-if-cached: got %d %q, want the origin's answer", resp.StatusCode, body)
	}
}

// TestCloudFront_EdgeIfNoneMatchOverridesIfModifiedSince — a viewer whose
// entity tag no longer matches gets the object, whatever date it also sends.
func TestCloudFront_EdgeIfNoneMatchOverridesIfModifiedSince(t *testing.T) {
	t.Parallel()

	origin := newEdgeOrigin(t, func(w http.ResponseWriter, _ *http.Request, _ int) {
		w.Header().Set("ETag", `"v2"`)
		w.Header().Set("Last-Modified", "Mon, 02 Jan 2006 15:04:05 GMT")
		_, _ = io.WriteString(w, "object")
	})
	distID := createEdgeDistribution(t, origin.url, "")

	edgeGet(t, distID, "/object")

	resp, body := edgeGet(t, distID, "/object", "If-None-Match", `"v1"`, "If-Modified-Since", "Tue, 03 Jan 2006 15:04:05 GMT")
	if resp.StatusCode != http.StatusOK || body != "object" {
		t.Errorf("got %d %q, want 200 with the object", resp.StatusCode, body)
	}
}

// TestCloudFront_InvalidationDropsCachedObjects — an invalidation path, with
// or without a trailing wildcard, removes what it names and nothing else.
func TestCloudFront_InvalidationDropsCachedObjects(t *testing.T) {
	t.Parallel()

	origin := newEdgeOrigin(t, numbered)
	distID := createEdgeDistribution(t, origin.url, "")
	paths := []string{"/a.txt", "/img/b.png", "/img/deep/c%20d.png", "/a.txt.bak", "/keep.txt"}

	for _, path := range paths {
		edgeGet(t, distID, path)
	}

	_, err := newCloudFrontClient(t).CreateInvalidation(t.Context(), &cloudfront.CreateInvalidationInput{
		DistributionId: aws.String(distID),
		InvalidationBatch: &cloudfronttypes.InvalidationBatch{
			CallerReference: aws.String(uniqueName("invalidation")),
			Paths:           &cloudfronttypes.Paths{Quantity: aws.Int32(2), Items: []string{"/a.txt", "/img/*"}},
		},
	})
	if err != nil {
		t.Fatalf("CreateInvalidation: %v", err)
	}

	for i, want := range []string{"2", "2", "2", "1", "1"} {
		if _, body := edgeGet(t, distID, paths[i]); body != want {
			t.Errorf("%s after the invalidation: got answer %q, want %q", paths[i], body, want)
		}
	}
}

// TestCloudFront_EdgeCacheKeyFollowsBehavior — the query strings, headers and
// cookies that the behavior's settings name split the cache, and no others.
func TestCloudFront_EdgeCacheKeyFollowsBehavior(t *testing.T) {
	t.Parallel()

	// The policy names the query string v, the headers Origin and
	// Accept-Language, every cookie but tracking, and Brotli.
	policy := createCachePolicy(t, newCloudFrontClient(t), cachePolicyConfig(uniqueName("test-cf-edge-cache-key")))
	origin := newEdgeOrigin(t, numbered)
	custom := createEdgeDistribution(t, origin.url, aws.ToString(policy.CachePolicy.Id))
	legacy := createEdgeDistribution(t, origin.url, "")

	// Each case requests one object twice.
	for name, tc := range map[string]struct {
		distID        string
		first, second []string
		query         [2]string
		shared        bool
	}{
		"ForwardedValues without query strings": {distID: legacy, query: [2]string{"?v=1", "?v=2"}, shared: true},
		"unnamed query string":                  {distID: custom, query: [2]string{"?v=1&utm=a", "?v=1&utm=b"}, shared: true},
		"named query string":                    {distID: custom, query: [2]string{"?v=1", "?v=2"}},
		"named header":                          {distID: custom, first: []string{"Accept-Language", "ja"}, second: []string{"Accept-Language", "en"}},
		"unnamed header":                        {distID: custom, first: []string{"X-Trace", "1"}, second: []string{"X-Trace", "2"}, shared: true},
		"named cookie":                          {distID: custom, first: []string{"Cookie", "id=1"}, second: []string{"Cookie", "id=2"}},
		"excluded cookie":                       {distID: custom, first: []string{"Cookie", "tracking=1"}, second: []string{"Cookie", "tracking=2"}, shared: true},
		"enabled encoding":                      {distID: custom, first: []string{"Accept-Encoding", "br"}, second: []string{"Accept-Encoding", "identity"}},
		"normalized encoding":                   {distID: custom, first: []string{"Accept-Encoding", "br"}, second: []string{"Accept-Encoding", "gzip, deflate, br"}, shared: true},
	} {
		path := "/" + strings.ReplaceAll(name, " ", "-")

		_, first := edgeGet(t, tc.distID, path+tc.query[0], tc.first...)
		_, second := edgeGet(t, tc.distID, path+tc.query[1], tc.second...)

		if (first == second) != tc.shared {
			t.Errorf("%s: answers %q and %q, shared = %v", name, first, second, tc.shared)
		}
	}
}
