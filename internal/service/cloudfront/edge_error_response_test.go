package cloudfront

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const (
	originContent   = "content"
	originPages     = "pages"
	errorsPattern   = "/errors/*"
	page404Path     = "/errors/404.html"
	page404Body     = "<h1>not here</h1>"
	missingPath     = "/missing.txt"
	contentMissing  = "origin 404 body"
	htmlContentType = "text/html"
)

// newContentOrigin answers /missing.txt with 404, /boom with 500 and anything
// else with 200 "content".
func newContentOrigin(t *testing.T) *httptest.Server {
	t.Helper()

	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case missingPath:
			http.Error(w, contentMissing, http.StatusNotFound)
		case "/boom":
			http.Error(w, "origin 500 body", http.StatusInternalServerError)
		default:
			_, _ = w.Write([]byte(originContent))
		}
	}))
	t.Cleanup(origin.Close)

	return origin
}

// newErrorPageDistribution routes `/errors/*` to pagesURL and everything else
// to contentURL, with the given custom error responses.
func newErrorPageDistribution(t *testing.T, contentURL, pagesURL string, responses ...CustomErrorResponseXML) *Service {
	t.Helper()

	pagesHost, pagesPort := splitHostPort(strings.TrimPrefix(pagesURL, "http://"))
	pagesOrigin := &OriginXML{DomainName: pagesHost, CustomOriginConfig: &CustomOriginConfigXML{HTTPPort: pagesPort, OriginProtocolPolicy: originPolicyHTTP}}

	return createErrorPageDistribution(t, New(NewMemoryStorage()), contentURL, pagesOrigin, &DefaultCacheBehaviorXML{}, responses...)
}

// createErrorPageDistribution creates in svc's storage a distribution that
// routes `/errors/*` to pagesOrigin and everything else to contentURL.
func createErrorPageDistribution(t *testing.T, svc *Service, contentURL string, pagesOrigin *OriginXML, pagesBehavior *DefaultCacheBehaviorXML, responses ...CustomErrorResponseXML) *Service {
	t.Helper()

	contentHost, contentPort := splitHostPort(strings.TrimPrefix(contentURL, "http://"))

	pagesBehavior.TargetOriginID = originPages
	pagesOrigin.ID = originPages

	if _, err := svc.storage.CreateDistribution(t.Context(), &CreateDistributionRequest{
		CallerReference: "custom-error-responses",
		Enabled:         true,
		Origins: &OriginsXML{Quantity: 2, Items: &OriginList{Origin: []OriginXML{
			{ID: originContent, DomainName: contentHost, CustomOriginConfig: &CustomOriginConfigXML{HTTPPort: contentPort, OriginProtocolPolicy: originPolicyHTTP}},
			*pagesOrigin,
		}}},
		// A default TTL far above every error TTL: errors must not pick it up.
		DefaultCacheBehavior: &DefaultCacheBehaviorXML{TargetOriginID: originContent, DefaultTTL: 86400},
		CacheBehaviors: &CacheBehaviorsXML{Quantity: 1, Items: []CacheBehaviorXML{
			{PathPattern: errorsPattern, DefaultCacheBehaviorXML: *pagesBehavior},
		}},
		CustomErrorResponses: &CustomErrorResponsesXML{
			Quantity: len(responses),
			Items:    &CustomErrorResponseListXML{CustomErrorResponse: responses},
		},
	}); err != nil {
		t.Fatalf("CreateDistribution: %v", err)
	}

	return svc
}

func TestEdge_CustomErrorResponseRespectsErrorCachingMinTTL(t *testing.T) {
	ttl30 := int64(30)
	ttl0 := int64(0)
	cases := []struct {
		name       string
		status     int
		minTTL     *int64
		originCC   string
		wantTTL    time.Duration
		wantCached bool
	}{
		{name: "configured_minimum_caches_error_and_page", status: http.StatusNotFound, minTTL: &ttl30, wantTTL: 30 * time.Second, wantCached: true},
		{name: "unset_minimum_defaults_to_ten_seconds", status: http.StatusNotFound, wantTTL: 10 * time.Second, wantCached: true},
		{name: "explicit_zero_without_origin_freshness_is_not_cached", status: http.StatusNotFound, minTTL: &ttl0, wantCached: false},
		{name: "explicit_zero_uses_origin_freshness", status: http.StatusNotFound, minTTL: &ttl0, originCC: "public, max-age=45", wantTTL: 45 * time.Second, wantCached: true},
		{name: "500_no_store_with_explicit_zero_is_not_cached", status: http.StatusInternalServerError, minTTL: &ttl0, originCC: "no-store, max-age=45", wantCached: false},
		{name: "404_no_store_disables_error_caching", status: http.StatusNotFound, minTTL: &ttl30, originCC: "no-store", wantCached: false},
		{name: "500_no_store_uses_configured_minimum", status: http.StatusInternalServerError, minTTL: &ttl30, originCC: "no-store, max-age=45", wantTTL: 30 * time.Second, wantCached: true},
		{name: "origin_max_age_extends_minimum", status: http.StatusNotFound, minTTL: &ttl30, originCC: "public, max-age=45", wantTTL: 45 * time.Second, wantCached: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			checkErrorCachingMinTTL(t, tc.status, tc.minTTL, tc.originCC, tc.wantTTL, tc.wantCached)
		})
	}
}

func checkErrorCachingMinTTL(t *testing.T, status int, minTTL *int64, originCC string, wantTTL time.Duration, wantCached bool) {
	t.Helper()

	var originHits, pageHits atomic.Int64

	content := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		originHits.Add(1)

		if originCC != "" {
			w.Header().Set("Cache-Control", originCC)
		}

		http.Error(w, "origin error", status)
	}))
	t.Cleanup(content.Close)

	pages := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		page := pageHits.Add(1)

		w.Header().Set("Content-Type", htmlContentType)
		w.Header().Set("X-Custom-Page", strconv.FormatInt(page, 10))
		_, _ = w.Write([]byte("page-" + strconv.FormatInt(page, 10)))
	}))
	t.Cleanup(pages.Close)

	// The entry of another code comes first: its TTL must not be picked up.
	otherTTL := int64(999)
	svc := newErrorPageDistribution(t, content.URL, pages.URL,
		CustomErrorResponseXML{ErrorCode: http.StatusBadGateway, ErrorCachingMinTTL: &otherTTL},
		CustomErrorResponseXML{
			ErrorCode:          status,
			ResponsePagePath:   page404Path,
			ResponseCode:       "200",
			ErrorCachingMinTTL: minTTL,
		})

	request := func(wantPage string) {
		t.Helper()

		assertCustomErrorPageResponse(t, callEdge(t, svc, http.MethodGet, missingPath, nil), wantPage)
	}

	checkErrorCachingMinTTLRequests(t, svc, &originHits, &pageHits, request, wantTTL, wantCached)
}

func checkErrorCachingMinTTLRequests(t *testing.T, svc *Service, originHits, pageHits *atomic.Int64, request func(string), wantTTL time.Duration, wantCached bool) {
	t.Helper()

	request("page-1")

	if wantCached {
		request("page-1")
	} else {
		request("page-2")
	}

	wantHits := int64(1)
	if !wantCached {
		wantHits = 2
	}

	assertErrorCachingMinTTLHitCounts(t, originHits, pageHits, wantHits, "after the initial requests")

	if !wantCached {
		return
	}

	for _, ttl := range edgeCacheEntryTTLs(svc.edgeCache) {
		if ttl != wantTTL {
			t.Errorf("cached response TTL = %s, want %s", ttl, wantTTL)
		}
	}

	setEdgeCacheAge(t, svc.edgeCache, wantTTL/2)

	request("page-1")

	assertErrorCachingMinTTLHitCounts(t, originHits, pageHits, 1, "before expiry")

	setEdgeCacheAge(t, svc.edgeCache, wantTTL+time.Second)

	request("page-2")

	assertErrorCachingMinTTLHitCounts(t, originHits, pageHits, 2, "after expiry")
}

func assertErrorCachingMinTTLHitCounts(t *testing.T, originHits, pageHits *atomic.Int64, want int64, when string) {
	t.Helper()

	if got := originHits.Load(); got != want {
		t.Errorf("content origin requests %s = %d, want %d", when, got, want)
	}

	if got := pageHits.Load(); got != want {
		t.Errorf("custom page requests %s = %d, want %d", when, got, want)
	}
}

func assertCustomErrorPageResponse(t *testing.T, response *httptest.ResponseRecorder, wantPage string) {
	t.Helper()

	if response.Code != http.StatusOK || response.Body.String() != wantPage {
		t.Errorf("got %d %q, want 200 %q", response.Code, response.Body.String(), wantPage)
	}

	wantPageNumber := strings.TrimPrefix(wantPage, "page-")
	if got := response.Header().Get("X-Custom-Page"); got != wantPageNumber {
		t.Errorf("X-Custom-Page = %q, want %q", got, wantPageNumber)
	}

	if got := response.Header().Get("Content-Type"); got != htmlContentType {
		t.Errorf("Content-Type = %q, want %q", got, htmlContentType)
	}
}

func edgeCacheEntryTTLs(c *edgeCache) []time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()

	var ttls []time.Duration

	for _, byBase := range c.entries {
		for _, variants := range byBase {
			for _, entry := range variants {
				ttls = append(ttls, entry.TTL)
			}
		}
	}

	return ttls
}

func setEdgeCacheAge(t *testing.T, c *edgeCache, age time.Duration) {
	t.Helper()

	storedAt := time.Now().Add(-age)

	c.mu.Lock()
	defer c.mu.Unlock()

	for _, byBase := range c.entries {
		for _, variants := range byBase {
			for _, entry := range variants {
				entry.StoredAt = storedAt
			}
		}
	}
}

// newUnreachableOrigin starts an origin that drops every request unanswered.
// Unlike a closed server's port, its port cannot be taken over by the origin of
// a test running in parallel.
func newUnreachableOrigin(t *testing.T) *httptest.Server {
	t.Helper()

	origin := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic(http.ErrAbortHandler)
	}))
	t.Cleanup(origin.Close)

	return origin
}

// TestEdge_CustomErrorResponseLeavesOtherResponses — successes, codes with no
// entry and caching-only entries reach the viewer unchanged, and so does the
// original error when the page origin cannot be reached.
func TestEdge_CustomErrorResponseLeavesOtherResponses(t *testing.T) {
	t.Parallel()

	down := newUnreachableOrigin(t)

	// The page origin answers here, so a page served for a code that has no
	// entry of its own would reach the viewer.
	ttl := int64(5)
	svc := newErrorPageDistribution(t, newContentOrigin(t).URL, newContentOrigin(t).URL,
		CustomErrorResponseXML{ErrorCode: http.StatusForbidden, ResponsePagePath: page404Path, ResponseCode: "403"},
		CustomErrorResponseXML{ErrorCode: http.StatusInternalServerError, ErrorCachingMinTTL: &ttl})

	for path, want := range map[string]struct {
		status int
		body   string
	}{
		"/index.html": {http.StatusOK, originContent},
		missingPath:   {http.StatusNotFound, contentMissing},
		"/boom":       {http.StatusInternalServerError, "origin 500 body"},
	} {
		if w := callEdge(t, svc, http.MethodGet, path, nil); w.Code != want.status || !strings.Contains(w.Body.String(), want.body) {
			t.Errorf("%s: got %d %q, want %d %q", path, w.Code, w.Body.String(), want.status, want.body)
		}
	}

	unreachable := newErrorPageDistribution(t, newContentOrigin(t).URL, down.URL,
		CustomErrorResponseXML{ErrorCode: http.StatusNotFound, ResponsePagePath: page404Path, ResponseCode: "200"})

	if w := callEdge(t, unreachable, http.MethodGet, missingPath, nil); w.Code != http.StatusNotFound || !strings.Contains(w.Body.String(), contentMissing) {
		t.Errorf("page origin unreachable: got %d %q, want the original 404", w.Code, w.Body.String())
	}
}

// TestEdge_CustomErrorPageRequestSignedByOAC — the page is requested with a GET
// of the edge's own: a page origin behind an origin access control gets the
// edge's signature, and none of the viewer's credentials, cookies, conditional
// or range headers, even under a no-override control whose behaviour forwards
// Authorization.
func TestEdge_CustomErrorPageRequestSignedByOAC(t *testing.T) {
	var (
		mu   sync.Mutex
		seen http.Header
	)

	pages := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = r.Header.Clone()
		mu.Unlock()

		_, _ = w.Write([]byte(page404Body))
	}))
	t.Cleanup(pages.Close)
	t.Setenv("KUMO_S3_BACKEND", pages.URL)

	store := NewMemoryStorage()

	oac, err := store.CreateOriginAccessControl(t.Context(), &OriginAccessControlConfig{Name: "pages", SigningProtocol: oacSigningProtocolSigV4, SigningBehavior: oacSigningNoOverride, OriginAccessControlOriginType: oacOriginTypeLambda})
	if err != nil {
		t.Fatalf("CreateOriginAccessControl: %v", err)
	}

	pagesOrigin := &OriginXML{DomainName: signingLambdaOrigin, CustomOriginConfig: &CustomOriginConfigXML{OriginProtocolPolicy: originPolicyHTTPS}, OriginAccessControlID: oac.ID}
	forwardsAuthorization := &DefaultCacheBehaviorXML{ForwardedValues: &ForwardedValuesXML{Headers: &HeadersXML{Quantity: 1, Items: []string{headerAuthorization}}}}
	svc := createErrorPageDistribution(t, New(store), newContentOrigin(t).URL, pagesOrigin, forwardsAuthorization,
		CustomErrorResponseXML{ErrorCode: http.StatusNotFound, ResponsePagePath: page404Path, ResponseCode: "200"})

	viewer := http.Header{
		headerAuthorization: {"AWS4-HMAC-SHA256 Credential=AKIAVIEWER/20261001/us-east-1/lambda/aws4_request, SignedHeaders=host, Signature=viewer"},
		"Cookie":            {"session=viewer"},
		hdrIfNoneMatch:      {`"viewer-etag"`},
		"Range":             {"bytes=0-3"},
	}

	if w := callEdge(t, svc, http.MethodGet, missingPath, viewer); w.Code != http.StatusOK || w.Body.String() != page404Body {
		t.Fatalf("got %d %q, want 200 %q", w.Code, w.Body.String(), page404Body)
	}

	mu.Lock()
	defer mu.Unlock()

	if auth := seen.Get(headerAuthorization); !strings.HasPrefix(auth, "AWS4-HMAC-SHA256 Credential="+edgeCredentials().AccessKeyID+"/") {
		t.Errorf("page request Authorization = %q, want the edge's own signature", auth)
	}

	for name := range viewer {
		if v := seen.Get(name); name != headerAuthorization && v != "" {
			t.Errorf("page origin got the viewer's %s: %q", name, v)
		}
	}
}

// TestEdge_CustomErrorPageRedirectKeepsOriginal — a page origin that answers
// the page request with a 3xx has not served the page: the redirect is not
// followed, and the viewer gets the original response instead of a redirect
// or an empty 304.
func TestEdge_CustomErrorPageRedirectKeepsOriginal(t *testing.T) {
	t.Parallel()

	for _, status := range []int{http.StatusFound, http.StatusNotModified} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			t.Parallel()

			pages := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/target.html" {
					_, _ = w.Write([]byte("redirect target"))

					return
				}

				w.Header().Set("Location", "/target.html")
				w.WriteHeader(status)
			}))
			t.Cleanup(pages.Close)

			svc := newErrorPageDistribution(t, newContentOrigin(t).URL, pages.URL,
				CustomErrorResponseXML{ErrorCode: http.StatusNotFound, ResponsePagePath: page404Path, ResponseCode: "200"})

			w := callEdge(t, svc, http.MethodGet, missingPath, nil)
			if w.Code != http.StatusNotFound || !strings.Contains(w.Body.String(), contentMissing) || w.Header().Get("Location") != "" {
				t.Errorf("got %d %q (Location %q), want the original 404", w.Code, w.Body.String(), w.Header().Get("Location"))
			}
		})
	}
}

// onlyDistribution returns the distribution the test setup created in svc.
func onlyDistribution(t *testing.T, svc *Service) *Distribution {
	t.Helper()

	mem, ok := svc.storage.(*MemoryStorage)
	if !ok {
		t.Fatalf("expected *MemoryStorage, got %T", svc.storage)
	}

	for _, dist := range mem.Distributions {
		return dist
	}

	t.Fatal("the test setup created no distribution")

	return nil
}
