package cloudfront

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Literals shared across this file's test cases.
const (
	hdrAcceptLanguage = "Accept-Language"
	testBucketName    = "mybucket"
	testOriginIDS3    = "s3-origin"
	cacheHit          = "Hit from kumo"
	cacheMiss         = "Miss from kumo"
	hdrIfNoneMatch    = "If-None-Match"
	hdrIfModified     = "If-Modified-Since"
	staleBody         = "old"
)

// TestEdge_ServesCachedRepresentation — a cached object answers GET with its
// whole body, its age, conditional requests with 304 and ranges with 206, and
// neither a HEAD response nor another query string's object stands in for it.
func TestEdge_ServesCachedRepresentation(t *testing.T) {
	t.Parallel()

	const (
		content      = "0123456789"
		etag         = `"v1"`
		lastModified = "Mon, 02 Jan 2006 15:04:05 GMT"
	)

	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "max-age=600")
		w.Header().Set("Age", "5")
		w.Header().Set("ETag", etag)
		w.Header().Set("Last-Modified", lastModified)
		_, _ = w.Write([]byte(content + r.URL.RawQuery))
	}))
	t.Cleanup(origin.Close)

	svc := setupEdge(t, origin.URL)

	if w := callEdge(t, svc, http.MethodHead, "/obj", nil); w.Code != http.StatusOK {
		t.Fatalf("HEAD: %d", w.Code)
	}

	if w := callEdge(t, svc, http.MethodGet, "/obj", nil); w.Body.String() != content || w.Header().Get(headerXCache) != cacheMiss {
		t.Fatalf("GET after HEAD: %q %q", w.Body.String(), w.Header().Get(headerXCache))
	}

	hit := callEdge(t, svc, http.MethodGet, "/obj", nil)
	if age, err := strconv.Atoi(hit.Header().Get("Age")); hit.Header().Get(headerXCache) != cacheHit || hit.Body.String() != content || err != nil || age < 5 {
		t.Errorf("hit: %q %q Age %q", hit.Header().Get(headerXCache), hit.Body.String(), hit.Header().Get("Age"))
	}

	assertNotModified(t, svc, etag, http.Header{hdrIfNoneMatch: {etag}})
	assertNotModified(t, svc, etag, http.Header{hdrIfModified: {lastModified}})

	part := callEdge(t, svc, http.MethodGet, "/obj", http.Header{"Range": {"bytes=2-4"}})
	if part.Code != http.StatusPartialContent || part.Body.String() != "234" || part.Header().Get("Content-Range") != "bytes 2-4/10" {
		t.Errorf("range: %d %q Content-Range %q", part.Code, part.Body.String(), part.Header().Get("Content-Range"))
	}

	if w := callEdge(t, svc, http.MethodGet, "/obj?v=2", nil); w.Body.String() != content+"v=2" {
		t.Errorf("another query string served %q", w.Body.String())
	}
}

// assertNotModified checks that the conditional request gets an empty 304
// carrying the cached ETag.
func assertNotModified(t *testing.T, svc *Service, etag string, condition http.Header) {
	t.Helper()

	if w := callEdge(t, svc, http.MethodGet, "/obj", condition); w.Code != http.StatusNotModified || w.Body.Len() != 0 || w.Header().Get("ETag") != etag {
		t.Errorf("%v: %d %q ETag %q, want an empty 304", condition, w.Code, w.Body.String(), w.Header().Get("ETag"))
	}
}

// newRevalidationOrigin starts an origin whose objects are stale on arrival,
// except /nocache. It confirms the cached version with a 304, but answers a new
// one for /changed. requests returns the headers of each request for a path.
func newRevalidationOrigin(t *testing.T) (originURL string, requests func(path string) []http.Header) {
	t.Helper()

	var (
		mu   sync.Mutex
		seen = map[string][]http.Header{}
	)

	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen[r.URL.Path] = append(seen[r.URL.Path], r.Header.Clone())
		mu.Unlock()

		conditional := r.Header.Get(hdrIfNoneMatch) == `"v1"`
		w.Header().Set("ETag", `"v1"`)

		switch {
		case r.URL.Path == "/nocache":
			w.Header().Set("Cache-Control", "no-cache, max-age=600")
		case conditional:
			w.Header().Set("Cache-Control", "max-age=600")
		default:
			// Stale on arrival: its age is already past max-age.
			w.Header().Set("Cache-Control", "max-age=60")
			w.Header().Set("Age", "61")
		}

		switch {
		case conditional && r.URL.Path == "/changed":
			w.Header().Set("ETag", `"v2"`)
			_, _ = w.Write([]byte("new"))
		case conditional:
			w.WriteHeader(http.StatusNotModified)
		default:
			_, _ = w.Write([]byte(staleBody))
		}
	}))
	t.Cleanup(origin.Close)

	return origin.URL, func(path string) []http.Header {
		mu.Lock()
		defer mu.Unlock()

		return seen[path]
	}
}

// TestEdge_RevalidatesStaleResponse — a stale entry is checked against the
// origin with the cache's validators, not the viewer's: a 304 keeps the cached
// body and renews it, a 200 replaces it, and no-cache is checked every time.
func TestEdge_RevalidatesStaleResponse(t *testing.T) {
	t.Parallel()

	originURL, requests := newRevalidationOrigin(t)
	svc := setupEdge(t, originURL)

	for _, tc := range []struct {
		path           string
		bodies         [3]string
		originRequests int
	}{
		{"/unchanged", [3]string{staleBody, staleBody, staleBody}, 2},
		{"/changed", [3]string{staleBody, "new", "new"}, 2},
		{"/nocache", [3]string{staleBody, staleBody, staleBody}, 3},
	} {
		for i, want := range tc.bodies {
			hdr := http.Header{}
			if i == 1 {
				hdr.Set(hdrIfModified, "Mon, 02 Jan 2006 15:04:05 GMT")
			}

			if w := callEdge(t, svc, http.MethodGet, tc.path, hdr); w.Code != http.StatusOK || w.Body.String() != want {
				t.Errorf("%s request %d: %d %q, want 200 %q", tc.path, i+1, w.Code, w.Body.String(), want)
			}
		}

		got := requests(tc.path)
		if len(got) != tc.originRequests {
			t.Errorf("%s reached the origin %d times, want %d", tc.path, len(got), tc.originRequests)
		}

		if len(got) > 1 && (got[1].Get(hdrIfNoneMatch) != `"v1"` || got[1].Get(hdrIfModified) != "") {
			t.Errorf("%s revalidated with %v", tc.path, got[1])
		}
	}
}

// TestEdge_StaleWhileRevalidate — inside the window a stale response is served
// at once and refreshed behind it; past the window the viewer waits for the
// origin.
func TestEdge_StaleWhileRevalidate(t *testing.T) {
	t.Parallel()

	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("If-None-Match") != "" {
			w.Header().Set("Cache-Control", "max-age=60")
			_, _ = w.Write([]byte("v2"))

			return
		}

		window, age := "600", "61"
		if r.URL.Path == "/past-window" {
			window, age = "10", "100"
		}

		directives := "max-age=60, stale-while-revalidate=" + window
		w.Header().Set("Cache-Control", directives)
		w.Header().Set("CDN-Cache-Control", directives)
		w.Header().Set("Age", age)
		w.Header().Set("ETag", `"v1"`)
		_, _ = w.Write([]byte("v1"))
	}))
	t.Cleanup(origin.Close)

	svc := setupEdge(t, origin.URL)
	get := func(path string) string {
		return callEdge(t, svc, http.MethodGet, path, nil).Body.String()
	}

	get("/past-window")

	if got := get("/past-window"); got != "v2" {
		t.Errorf("past the window: served %q, want the revalidated v2", got)
	}

	get("/in-window")

	if got := get("/in-window"); got != "v1" {
		t.Fatalf("inside the window: served %q, want the stale v1", got)
	}

	for deadline := time.Now().Add(5 * time.Second); get("/in-window") != "v2"; {
		if time.Now().After(deadline) {
			t.Fatal("the stale entry was never refreshed")
		}

		time.Sleep(10 * time.Millisecond)
	}
}

// TestEdge_UnreachableOriginIs502 — a miss whose origin cannot be reached is a
// gateway error, not a success.
func TestEdge_UnreachableOriginIs502(t *testing.T) {
	t.Parallel()

	origin := newUnreachableOrigin(t)

	if w := callEdge(t, setupEdge(t, origin.URL), http.MethodGet, "/x", nil); w.Code != http.StatusBadGateway {
		t.Errorf("got %d %q, want 502", w.Code, w.Body.String())
	}
}

// TestEdge_VarySplit confirms two requests differing in a Vary'd
// header land on different cache variants.
func TestEdge_VarySplit(t *testing.T) {
	t.Parallel()

	var hits atomic.Int64

	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Cache-Control", "public, max-age=60")
		w.Header().Set("Vary", hdrAcceptLanguage)
		_, _ = w.Write([]byte("lang=" + r.Header.Get(hdrAcceptLanguage)))
	}))
	t.Cleanup(origin.Close)

	svc := setupEdge(t, origin.URL)

	for _, lang := range []string{"en", "ja", "en"} {
		if w := callEdge(t, svc, http.MethodGet, "/translated", http.Header{hdrAcceptLanguage: {lang}}); w.Body.String() != "lang="+lang {
			t.Errorf("Accept-Language %s served %q", lang, w.Body.String())
		}
	}

	if hits.Load() != 2 {
		t.Errorf("origin hits = %d, want one per language", hits.Load())
	}
}

func TestEdgeCache_StoreEvictsOldestEntriesAtCap(t *testing.T) {
	t.Parallel()

	c := newEdgeCache()

	for i := range 1100 {
		c.store("dist", fmt.Sprintf("/asset-%04d", i), &cacheEntry{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Cache-Control": {"public, max-age=60"}},
			Body:       []byte("payload"),
			StoredAt:   time.Unix(int64(i), 0),
			TTL:        time.Minute,
		})
	}

	if got := edgeCacheEntryCount(c); got > 1024 {
		t.Fatalf("edge cache entry count = %d, want <= 1024", got)
	}

	if _, ok := c.lookup("dist", "/asset-0000", httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/asset-0000", http.NoBody)); ok {
		t.Fatalf("oldest entry should have been evicted")
	}

	if _, ok := c.lookup("dist", "/asset-1099", httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/asset-1099", http.NoBody)); !ok {
		t.Fatalf("newest entry should remain cached")
	}
}

func edgeCacheEntryCount(c *edgeCache) int {
	c.mu.Lock()
	defer c.mu.Unlock()

	total := 0

	for _, dm := range c.entries {
		for _, variants := range dm {
			total += len(variants)
		}
	}

	return total
}

// TestS3BucketFromDomain — the virtual-hosted S3 host names the edge serves
// from kumo's own S3.
func TestS3BucketFromDomain(t *testing.T) {
	t.Parallel()

	for domain, want := range map[string]string{
		"mybucket.s3.amazonaws.com":           testBucketName,
		"mybucket.s3-us-west-2.amazonaws.com": testBucketName,
		"mybucket.example.com":                "",
	} {
		if got := s3BucketFromDomain(domain); got != want {
			t.Errorf("s3BucketFromDomain(%q) = %q, want %q", domain, got, want)
		}
	}
}

// TestEdge_S3OriginPath — an S3 origin is read path-style from kumo's S3,
// under the origin's OriginPath.
func TestEdge_S3OriginPath(t *testing.T) {
	var gotPath string

	fakeS3 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		_, _ = w.Write([]byte("object"))
	}))
	t.Cleanup(fakeS3.Close)
	t.Setenv("KUMO_S3_BACKEND", fakeS3.URL)

	svc := New(NewMemoryStorage())

	if _, err := svc.storage.CreateDistribution(t.Context(), &CreateDistributionRequest{
		CallerReference: testOriginIDS3,
		Enabled:         true,
		Origins: &OriginsXML{Quantity: 1, Items: &OriginList{Origin: []OriginXML{{
			ID:             testOriginIDS3,
			DomainName:     oacTestS3Domain,
			OriginPath:     "/v1",
			S3OriginConfig: &S3OriginConfigXML{},
		}}}},
		DefaultCacheBehavior: &DefaultCacheBehaviorXML{TargetOriginID: testOriginIDS3},
	}); err != nil {
		t.Fatalf("CreateDistribution: %v", err)
	}

	if w := callEdge(t, svc, http.MethodGet, "/path/to/object.txt", nil); w.Code != http.StatusOK || w.Body.String() != "object" {
		t.Fatalf("got %d %q", w.Code, w.Body.String())
	}

	if want := "/" + testBucketName + "/v1/path/to/object.txt"; gotPath != want {
		t.Errorf("upstream path %q, want %q", gotPath, want)
	}
}

// setupEdge wires a Service with one distribution pointing at the
// given upstream. The upstream URL is parsed and split into
// host:port + scheme so it lands in CustomOriginConfig the same way
// terraform would author it.
func setupEdge(t *testing.T, originURL string) *Service {
	t.Helper()

	svc := New(NewMemoryStorage())

	// Strip the http:// prefix to get host:port.
	host := strings.TrimPrefix(originURL, "http://")

	hostOnly, port := splitHostPort(host)

	_, err := svc.storage.CreateDistribution(context.Background(), &CreateDistributionRequest{
		CallerReference: "test",
		Enabled:         true,
		Origins: &OriginsXML{
			Quantity: 1,
			Items: &OriginList{
				Origin: []OriginXML{{
					ID:         "origin-1",
					DomainName: hostOnly,
					CustomOriginConfig: &CustomOriginConfigXML{
						HTTPPort:             port,
						OriginProtocolPolicy: originPolicyHTTP,
					},
				}},
			},
		},
		DefaultCacheBehavior: &DefaultCacheBehaviorXML{
			TargetOriginID:  "origin-1",
			ForwardedValues: &ForwardedValuesXML{QueryString: true},
			MinTTL:          0,
			DefaultTTL:      86400,
			MaxTTL:          31536000,
		},
	})
	if err != nil {
		t.Fatalf("CreateDistribution: %v", err)
	}

	return svc
}

// splitHostPort separates "host:port" into ("host", port). Returns
// port=80 when no port is in the input.
func splitHostPort(hp string) (string, int) {
	idx := strings.LastIndex(hp, ":")
	if idx < 0 {
		return hp, 80
	}

	host := hp[:idx]
	port := 0

	for _, c := range hp[idx+1:] {
		if c < '0' || c > '9' {
			return host, 80
		}

		port = port*10 + int(c-'0')

		if port > 65535 {
			return host, 80
		}
	}

	return host, port
}

// callEdge invokes Service.Edge directly with the supplied method, path
// (which may carry a query string) and headers.
func callEdge(t *testing.T, svc *Service, method, path string, hdr http.Header) *httptest.ResponseRecorder {
	t.Helper()

	// Find the (only) distribution the test setup created.
	mem, ok := svc.storage.(*MemoryStorage)
	if !ok {
		t.Fatalf("expected *MemoryStorage, got %T", svc.storage)
	}

	var distID string
	for id := range mem.Distributions {
		distID = id
	}

	path = strings.TrimPrefix(path, "/")
	route, _, _ := strings.Cut(path, "?")

	req := httptest.NewRequestWithContext(t.Context(), method, "/kumo/cdn/"+distID+"/"+path, http.NoBody)
	req.SetPathValue("distributionId", distID)
	req.SetPathValue("path", route)

	for k, vs := range hdr {
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}

	w := httptest.NewRecorder()
	svc.Edge(w, req)

	return w
}
