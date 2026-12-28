package cloudfront

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/sivchari/kumo/internal/httpclient"
	"github.com/sivchari/kumo/internal/panics"
	"github.com/sivchari/kumo/internal/service"
	"github.com/sivchari/kumo/internal/service/cloudfront/cache"
	"github.com/sivchari/kumo/internal/vhost"
)

const maxEdgeCacheEntries = 1024

// headerXCache is the response header in which the edge tells the viewer how
// it served the response ("Hit from kumo", "Miss from kumo", ...).
const headerXCache = "X-Cache"

const headerHost = "Host"

// originPolicyHTTP is the CustomOriginConfig.OriginProtocolPolicy value that
// forces plain HTTP to the origin, regardless of the viewer's own scheme.
const (
	originPolicyHTTP  = "http-only"
	originPolicyHTTPS = "https-only"

	originPolicyMatchViewer = "match-viewer"
)

// cacheEntry is one cached response variant for a distribution.
type cacheEntry struct {
	StatusCode           int
	Header               http.Header
	Body                 []byte
	StoredAt             time.Time
	InitialAge           time.Duration // Age the upstream reported on store
	TTL                  time.Duration
	ErrorResponse        bool              // ErrorCachingMinTTL, not ordinary behavior TTLs, controls freshness
	StaleWhileRevalidate time.Duration     // window after TTL during which a stale serve+async revalidate is allowed
	StaleIfError         time.Duration     // window after TTL during which an origin error allows serving stale
	HasStaleIfError      bool              // without the directive there is no such window limit
	Vary                 []string          // header names that pinned this variant
	VaryValues           map[string]string // request values seen at store time
	revalidating         bool              // guards against duplicate background revalidations
	retryAt              time.Time         // the failing origin is not asked before this
	revalidateMu         sync.Mutex        // protects `revalidating` and `retryAt`
}

// holdOrigin keeps requests for the entry from asking its origin until then.
func (e *cacheEntry) holdOrigin(until time.Time) {
	e.revalidateMu.Lock()
	defer e.revalidateMu.Unlock()

	e.retryAt = until
}

// originHeld reports whether holdOrigin still applies.
func (e *cacheEntry) originHeld(now time.Time) bool {
	e.revalidateMu.Lock()
	defer e.revalidateMu.Unlock()

	return now.Before(e.retryAt)
}

// age is the entry's current age — RFC 9111 §5.1: time we've held it
// + Age the origin reported when we stored it.
func (e *cacheEntry) age(now time.Time) time.Duration {
	return now.Sub(e.StoredAt) + e.InitialAge
}

// edgeCache stores responses keyed by (distId, base) where base is
// an edgeCacheKey. Each base can hold multiple variants — one
// per Vary'd header value combination. Concurrency-safe.
//
// The two-level layout matches RFC 7234's "secondary key": the base
// gets you to the resource, the variant list resolves the right
// representation given the request's Vary'd headers.
type edgeCache struct {
	mu      sync.Mutex
	entries map[string]map[string][]*cacheEntry // distId → base → variants
}

func newEdgeCache() *edgeCache {
	return &edgeCache{entries: make(map[string]map[string][]*cacheEntry)}
}

// lookup finds a variant whose Vary'd header values match those on the
// request. Returns (nil, false) if no matching variant exists.
func (c *edgeCache) lookup(distID, base string, r *http.Request) (*cacheEntry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	dm, ok := c.entries[distID]
	if !ok {
		return nil, false
	}

	for _, v := range dm[base] {
		if matchesVary(v, r) {
			return v, true
		}
	}

	return nil, false
}

// store adds (or replaces) the variant for the given Vary values.
func (c *edgeCache) store(distID, base string, entry *cacheEntry) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.entries[distID] == nil {
		c.entries[distID] = make(map[string][]*cacheEntry)
	}

	// Replace any existing variant with the same Vary signature.
	variants := c.entries[distID][base]
	for i, v := range variants {
		if sameVarySignature(v, entry) {
			variants[i] = entry
			c.entries[distID][base] = variants

			return
		}
	}

	c.entries[distID][base] = append(variants, entry)
	c.evictOldestLocked(maxEdgeCacheEntries)
}

// remove drops entry from the variants stored under base.
func (c *edgeCache) remove(distID, base string, entry *cacheEntry) {
	c.mu.Lock()
	defer c.mu.Unlock()

	variants := c.entries[distID][base]

	if i := slices.Index(variants, entry); i >= 0 {
		c.entries[distID][base] = slices.Delete(variants, i, i+1)

		if len(c.entries[distID][base]) == 0 {
			delete(c.entries[distID], base)
		}
	}
}

// invalidate drops the distribution's objects that any invalidation path
// names, every variant of them.
func (c *edgeCache) invalidate(distID string, paths []string) {
	c.mu.Lock()
	defer c.mu.Unlock()

	for base := range c.entries[distID] {
		object, _, _ := strings.Cut(base, "\n")
		named := func(path string) bool { return invalidationPathNames(path, object) }

		if slices.ContainsFunc(paths, named) {
			delete(c.entries[distID], base)
		}
	}
}

// invalidationPathNames reports whether an invalidation path names the
// edgeObject. A trailing `*` stands for any characters, elsewhere it is
// literal, and the query string counts when it is part of the cache key.
// Both sides are compared decoded, so either spelling of a character matches.
//
// https://docs.aws.amazon.com/AmazonCloudFront/latest/DeveloperGuide/invalidation-specifying-objects.html
func invalidationPathNames(path, object string) bool {
	path, object = unescapePath(path), unescapePath(object)

	if prefix, ok := strings.CutSuffix(path, "*"); ok {
		return strings.HasPrefix(object, prefix)
	}

	return object == path
}

// unescapePath percent-decodes s, keeping it as it is when it is not encoded
// properly.
func unescapePath(s string) string {
	decoded, err := url.PathUnescape(s)
	if err != nil {
		return s
	}

	return decoded
}

func (c *edgeCache) evictOldestLocked(maxEntries int) {
	if maxEntries <= 0 {
		return
	}

	total := 0
	oldestDistID := ""
	oldestBase := ""
	oldestIndex := -1
	oldestStoredAt := time.Time{}

	for distID, dm := range c.entries {
		for base, variants := range dm {
			for i, entry := range variants {
				total++

				if oldestIndex == -1 || entry.StoredAt.Before(oldestStoredAt) {
					oldestDistID = distID
					oldestBase = base
					oldestIndex = i
					oldestStoredAt = entry.StoredAt
				}
			}
		}
	}

	if total <= maxEntries || oldestIndex == -1 {
		return
	}

	variants := c.entries[oldestDistID][oldestBase]
	variants = append(variants[:oldestIndex], variants[oldestIndex+1:]...)

	if len(variants) == 0 {
		delete(c.entries[oldestDistID], oldestBase)
	} else {
		c.entries[oldestDistID][oldestBase] = variants
	}

	if len(c.entries[oldestDistID]) == 0 {
		delete(c.entries, oldestDistID)
	}
}

// matchesVary reports whether the request's headers for the entry's
// recorded Vary list equal the ones it was stored with.
//
// Comparison is normalised: leading/trailing whitespace stripped,
// internal whitespace runs collapsed, comma-separated tokens trimmed
// individually. Case sensitivity follows the field-line value rule
// (Accept-Language / Accept-Encoding are tokens — case-insensitive;
// others fall back to byte equality after whitespace normalisation).
func matchesVary(e *cacheEntry, r *http.Request) bool {
	if len(e.Vary) == 0 {
		return true
	}

	for _, name := range e.Vary {
		if !varyValueEqual(name, r.Header.Get(name), e.VaryValues[name]) {
			return false
		}
	}

	return true
}

// varyValueEqual compares two values for the named Vary header after
// normalisation.
func varyValueEqual(name, a, b string) bool {
	an := normaliseVaryValue(name, a)
	bn := normaliseVaryValue(name, b)

	return an == bn
}

// normaliseVaryValue trims and collapses internal whitespace. For
// token-list headers (Accept-Encoding / Accept-Language) it also
// lowercases — those headers' grammars treat values case-insensitively.
func normaliseVaryValue(name, value string) string {
	out := collapseWhitespace(strings.TrimSpace(value))

	switch strings.ToLower(name) {
	case "accept-encoding", "accept-language":
		// Per RFC 9110, content-coding / language-tag tokens are
		// case-insensitive.
		out = strings.ToLower(out)
	}

	return out
}

// collapseWhitespace replaces runs of HTAB/SP with a single SP and
// trims spaces around comma separators.
func collapseWhitespace(s string) string {
	var b strings.Builder

	prevSpace := false

	for _, r := range s {
		if r == ' ' || r == '\t' {
			if !prevSpace {
				b.WriteByte(' ')

				prevSpace = true
			}

			continue
		}

		prevSpace = false

		b.WriteRune(r)
	}

	out := b.String()
	out = strings.ReplaceAll(out, " ,", ",")
	out = strings.ReplaceAll(out, ", ", ",")

	return out
}

// sameVarySignature checks two entries declare the same Vary headers
// AND equivalent values (used during store to overwrite stale
// variants).
func sameVarySignature(a, b *cacheEntry) bool {
	if len(a.Vary) != len(b.Vary) {
		return false
	}

	for i, name := range a.Vary {
		if name != b.Vary[i] {
			return false
		}

		if !varyValueEqual(name, a.VaryValues[name], b.VaryValues[name]) {
			return false
		}
	}

	return true
}

// Edge handles requests routed through `/kumo/cdn/{distId}/{path...}`.
// It implements the CloudFront edge caching contract:
//
//  1. Resolve the distribution + chosen origin.
//  2. For non-safe methods (PUT / POST / DELETE / PATCH), pass through
//     to the origin without consulting or storing the cache.
//  3. For safe methods (GET / HEAD), look up the cache.
//  4. If fresh:
//     - client conditional (If-None-Match / If-Modified-Since)
//     satisfied by the cached entry → 304 Not Modified
//     - Range request → 206 Partial Content from the cached body
//     - otherwise → 200 with `X-Cache: Hit from kumo` and `Age`
//  5. If stale or MustRevalidate: revalidate with the origin using
//     conditional headers built from the cached validators. 304 from
//     origin extends the entry's freshness; 200 replaces it; a failing
//     origin leaves the entry to be served stale. Within
//     stale-while-revalidate the stale entry is served first.
//  6. On a true miss: fetch, evaluate cacheability + TTL via `cache/`,
//     store when allowed, and serve with `X-Cache: Miss from kumo`.
func (s *Service) Edge(w http.ResponseWriter, r *http.Request) {
	distID := r.PathValue("distributionId")

	dist, err := s.storage.GetDistribution(r.Context(), distID)
	if err != nil {
		http.Error(w, "no such distribution: "+distID, http.StatusNotFound)

		return
	}

	if !applyDistributionSettings(w, r, dist.DistributionConfig) {
		return
	}

	w = s.applyResponseHeadersPolicy(w, r, dist)
	// Responses serveEdge writes that match a custom error response are
	// replaced by its error page.
	w = s.applyCustomErrorResponses(w, r, dist)
	s.serveEdge(w, r, distID, dist)
}

// serveEdge serves a request for an existing distribution, steps 1 to 6 of
// Edge.
func (s *Service) serveEdge(w http.ResponseWriter, r *http.Request, distID string, dist *Distribution) {
	// The matched cache behaviour drives signed-URL enforcement, the origin,
	// the cache key and the TTLs below. The key starts with the path, which
	// alone selects the behaviour, so entries can never cross behaviours.
	behavior := resolveBehavior(dist, r.PathValue("path"))

	if !allowViewer(w, r, behavior) || !s.checkEdgeSigning(w, r, dist, behavior) {
		return
	}

	target, ok := s.resolveUpstream(w, r, dist, behavior)
	if !ok {
		return
	}

	if !isCacheableMethod(r.Method) {
		s.passthrough(w, r, target)

		return
	}

	cfg, ok := s.edgeCacheConfig(r.Context(), behavior)
	if !ok {
		http.Error(w, "distribution missing DefaultCacheBehavior", http.StatusServiceUnavailable)

		return
	}

	settings := s.cacheKeySettings(r.Context(), behavior)
	if settings.everyHeader {
		s.passthrough(w, r, target)

		return
	}

	// The viewer's Cache-Control and Pragma play no part in what follows:
	// "CloudFront ignores those header fields in viewer requests"
	// (https://docs.aws.amazon.com/AmazonCloudFront/latest/DeveloperGuide/Expiration.html).
	base := edgeCacheKey(r, r.PathValue("path"), &settings)

	if s.tryServeFromCache(w, r, distID, base, target, cfg, dist) {
		return
	}

	upstream, err := fetchOrigin(target, r)
	if err != nil {
		http.Error(w, "origin fetch failed: "+err.Error(), http.StatusBadGateway)

		return
	}

	storeEdgeResponse(s.edgeCache, distID, base, r, upstream, cfg, dist)
	writeUpstream(w, upstream, "Miss from kumo", 0)
}

// tryServeFromCache serves the request from its cached entry, revalidating a
// stale one first. It returns false, having written nothing, when nothing is
// cached.
func (s *Service) tryServeFromCache(w http.ResponseWriter, r *http.Request, distID, base string, target upstreamTarget, cfg cache.DistributionConfig, dist *Distribution) bool {
	entry, hit := s.edgeCache.lookup(distID, base, r)
	if !hit {
		return false
	}

	now := time.Now()
	age := entry.age(now)
	staleness := age - entry.TTL
	serverForcesRevalidate := cache.MustRevalidate(entry.Header) && !entry.ErrorResponse

	switch {
	case !serverForcesRevalidate && staleness < 0:
	// An origin that just failed is left alone for the error caching TTL.
	case entry.originHeld(now) && servesStaleOnError(entry, cfg, staleness):
	case !serverForcesRevalidate && staleness > 0 && staleness <= staleWindow(entry.StaleWhileRevalidate, cfg):
		s.kickBackgroundRevalidate(distID, base, r, entry, target, cfg, dist)
	default:
		s.revalidate(w, r, distID, base, entry, target, cfg, dist)

		return true
	}

	serveFromCache(w, r, entry, age)

	return true
}

// staleWindow caps a stale-while-revalidate or stale-if-error duration at the
// behavior's maximum TTL, as CloudFront does.
func staleWindow(directive time.Duration, cfg cache.DistributionConfig) time.Duration {
	if cfg.MaxTTL > 0 || cfg.CachePolicy {
		return min(directive, cfg.MaxTTL)
	}

	return directive
}

// servesStaleOnError reports whether entry may answer, staleness past its TTL,
// while the origin fails: without stale-if-error for as long as it is cached,
// with it only that long. A cached error is never served stale.
//
// https://docs.aws.amazon.com/AmazonCloudFront/latest/DeveloperGuide/Expiration.html
func servesStaleOnError(entry *cacheEntry, cfg cache.DistributionConfig, staleness time.Duration) bool {
	switch {
	case entry.ErrorResponse:
		return false
	case !entry.HasStaleIfError:
		return true
	}

	return entry.StaleIfError > 0 && staleness <= staleWindow(entry.StaleIfError, cfg)
}

// kickBackgroundRevalidate launches a goroutine that revalidates the
// entry against the origin, deduplicating concurrent attempts on the
// same key via a per-entry mutex flag. The current request is served
// stale by the caller; this goroutine just keeps the cache fresh for
// the next one.
func (s *Service) kickBackgroundRevalidate(distID, base string, r *http.Request, entry *cacheEntry, target upstreamTarget, cfg cache.DistributionConfig, dist *Distribution) {
	entry.revalidateMu.Lock()
	if entry.revalidating {
		entry.revalidateMu.Unlock()

		return
	}

	entry.revalidating = true
	entry.revalidateMu.Unlock()

	// Detach the request from the response writer's lifecycle —
	// the original handler returns immediately after we serve stale.
	cloned := r.Clone(context.Background())
	// This request is the cache's own: it wants the whole object.
	cloned.Header.Del("Range")
	cloned.Header.Del("If-Range")

	go func() {
		defer func() {
			entry.revalidateMu.Lock()
			entry.revalidating = false
			entry.revalidateMu.Unlock()
		}()
		defer panics.Recover("cloudfront: background revalidation panicked", "distributionId", distID, "origin", target.url)

		if _, _, err := s.askOrigin(cloned, distID, base, entry, target, cfg, dist); err != nil {
			slog.Debug("cloudfront: background revalidation failed", "distributionId", distID, "error", err)
		}
	}()
}

// askOrigin revalidates entry and updates the cache with the answer. It
// returns the entry to serve when the stored object still stands, because the
// origin says it has not changed or because the origin fails and the object may
// be served stale, and the origin's response otherwise.
func (s *Service) askOrigin(r *http.Request, distID, base string, entry *cacheEntry, target upstreamTarget, cfg cache.DistributionConfig, dist *Distribution) (*cacheEntry, *originResponse, error) {
	upstream, err := revalidateOrigin(target, r, cache.ConditionalHeaders(entry.Header))
	now := time.Now()

	if err == nil && upstream.StatusCode == http.StatusNotModified {
		refreshed := refreshedEntry(entry, upstream.Header, cfg, now, dist)
		s.edgeCache.store(distID, base, refreshed)

		return refreshed, nil, nil
	}

	// An origin that cannot be reached counts as a 502.
	status := http.StatusBadGateway
	if err == nil {
		status = upstream.StatusCode
	}

	if status >= http.StatusInternalServerError && servesStaleOnError(entry, cfg, entry.age(now)-entry.TTL) {
		entry.holdOrigin(now.Add(errorCachingMinimumTTL(dist, status)))

		return entry, nil, nil
	}

	if err != nil {
		return nil, nil, err
	}

	// The answer replaces the object, even when it cannot be cached itself,
	// unless it only answers the viewer's Range or If-* headers.
	switch upstream.StatusCode {
	case http.StatusPartialContent, http.StatusPreconditionFailed, http.StatusRequestedRangeNotSatisfiable:
	default:
		s.edgeCache.remove(distID, base, entry)
		storeEdgeResponse(s.edgeCache, distID, base, r, upstream, cfg, dist)
	}

	return nil, upstream, nil
}

// serveFromCache writes the cached entry, honouring client
// preconditions (If-None-Match / If-Modified-Since → 304) and Range
// requests (→ 206 Partial Content) before falling back to the full
// 200 response.
func serveFromCache(w http.ResponseWriter, r *http.Request, entry *cacheEntry, age time.Duration) {
	// Preconditions and ranges only apply to a 200 (RFC 9110 Sections 13.2.1
	// and 14.2).
	if entry.StatusCode != http.StatusOK {
		writeFullCached(w, entry, age)

		return
	}

	// If-Modified-Since only counts without If-None-Match (RFC 9110 Section
	// 13.2.2).
	unmodified := r.Header.Get("If-None-Match") == "" && cache.IfModifiedSinceSatisfied(r.Header, entry.Header)
	if unmodified || cache.IfNoneMatchSatisfied(r.Header, entry.Header) {
		writeNotModified(w, entry, age)

		return
	}

	// Range is defined for GET alone.
	if rangeHeader := r.Header.Get("Range"); rangeHeader != "" && r.Method == http.MethodGet {
		size := int64(len(entry.Body))

		if start, end, ok := cache.ParseRange(rangeHeader, size); ok {
			writePartialContent(w, entry, start, end, age)

			return
		}

		if cache.RangeUnsatisfiable(rangeHeader, size) {
			w.Header().Set("Content-Range", fmt.Sprintf("bytes */%d", size))
			w.Header().Set(headerXCache, "Hit from kumo")
			w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)

			return
		}
	}

	writeFullCached(w, entry, age)
}

// revalidate answers the request after asking the origin about its stale
// entry.
func (s *Service) revalidate(w http.ResponseWriter, r *http.Request, distID, base string, entry *cacheEntry, target upstreamTarget, cfg cache.DistributionConfig, dist *Distribution) {
	stored, upstream, err := s.askOrigin(r, distID, base, entry, target, cfg, dist)

	switch {
	case err != nil:
		http.Error(w, "origin revalidate failed: "+err.Error(), http.StatusBadGateway)
	case stored != nil:
		serveFromCache(w, r, stored, stored.age(time.Now()))
	default:
		writeUpstream(w, upstream, "Miss from kumo", 0)
	}
}

// refreshedEntry returns a replacement cache entry with the headers a
// 304 response brought back. RFC 9111 Section 4.3.4 says the cache
// replaces validators / cache directives but keeps the rest.
func refreshedEntry(entry *cacheEntry, fresh http.Header, cfg cache.DistributionConfig, now time.Time, dist *Distribution) *cacheEntry {
	header := entry.Header.Clone()
	// The object is as old as the 304 says, not as old as it first arrived.
	header.Del("Age")

	for _, h := range []string{"Age", "Cache-Control", "CDN-Cache-Control", "ETag", "Last-Modified", "Expires", "Vary", "Date"} {
		if v := fresh.Get(h); v != "" {
			header.Set(h, v)
		}
	}

	vary := append([]string(nil), entry.Vary...)
	varyValues := make(map[string]string, len(entry.VaryValues))

	for k, v := range entry.VaryValues {
		varyValues[k] = v
	}

	ttl := cache.EffectiveTTL(header, cfg, now)
	if entry.ErrorResponse {
		ttl, _ = errorResponseCacheTTL(dist, entry.StatusCode, header, cfg, now)
	}

	stale := cache.ReadStaleDirectives(header)

	return &cacheEntry{
		StatusCode:           entry.StatusCode,
		Header:               header,
		Body:                 append([]byte(nil), entry.Body...),
		StoredAt:             now,
		InitialAge:           cache.InitialAge(header),
		TTL:                  ttl,
		ErrorResponse:        entry.ErrorResponse,
		StaleWhileRevalidate: stale.StaleWhileRevalidate,
		StaleIfError:         stale.StaleIfError,
		HasStaleIfError:      stale.HasStaleIfError,
		Vary:                 vary,
		VaryValues:           varyValues,
	}
}

// writeNotModified writes a 304 with only the headers RFC 9111 §4.1
// permits to accompany it.
func writeNotModified(w http.ResponseWriter, entry *cacheEntry, age time.Duration) {
	for _, h := range []string{"ETag", "Last-Modified", "Cache-Control", "Date", "Content-Location", "Vary"} {
		if v := entry.Header.Get(h); v != "" {
			w.Header().Set(h, v)
		}
	}

	w.Header().Set(headerXCache, "Hit from kumo")

	if age > 0 {
		w.Header().Set("Age", strconv.FormatInt(int64(age.Seconds()), 10))
	}

	w.WriteHeader(http.StatusNotModified)
}

// writePartialContent writes a 206 from the cached body slice.
func writePartialContent(w http.ResponseWriter, entry *cacheEntry, start, end int64, age time.Duration) {
	for k, vs := range entry.Header {
		// Skip Content-Length — recomputed below from the slice.
		if http.CanonicalHeaderKey(k) == "Content-Length" {
			continue
		}

		for _, v := range vs {
			w.Header().Add(k, v)
		}
	}

	length := end - start + 1

	w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, len(entry.Body)))
	w.Header().Set("Content-Length", strconv.FormatInt(length, 10))
	w.Header().Set(headerXCache, "Hit from kumo")

	if age > 0 {
		w.Header().Set("Age", strconv.FormatInt(int64(age.Seconds()), 10))
	}

	w.WriteHeader(http.StatusPartialContent)
	_, _ = w.Write(entry.Body[start : end+1])
}

// writeFullCached is the original 200-from-cache path.
func writeFullCached(w http.ResponseWriter, entry *cacheEntry, age time.Duration) {
	for k, vs := range entry.Header {
		for _, v := range vs {
			w.Header().Add(k, v)
		}
	}

	w.Header().Set(headerXCache, "Hit from kumo")
	w.Header().Set("Age", strconv.FormatInt(int64(age.Seconds()), 10))
	w.WriteHeader(entry.StatusCode)
	_, _ = w.Write(entry.Body)
}

// isCacheableMethod returns true for the HTTP methods CloudFront ever
// considers caching. Everything else passes through.
func isCacheableMethod(m string) bool {
	return m == http.MethodGet || m == http.MethodHead
}

// isHopByHopHeader reports whether the given header is per-hop and
// must not be propagated through a proxy (RFC 7230 §6.1).
func isHopByHopHeader(name string) bool {
	switch http.CanonicalHeaderKey(name) {
	case "Connection",
		"Keep-Alive",
		"Proxy-Authenticate",
		"Proxy-Authorization",
		"Te",
		"Trailers",
		"Transfer-Encoding",
		"Upgrade",
		headerHost:
		return true
	}

	return false
}

// passthrough forwards the request body verbatim, returns the response
// without touching the cache. Used for PUT / POST / DELETE / PATCH.
func (s *Service) passthrough(w http.ResponseWriter, r *http.Request, target upstreamTarget) {
	upstream, err := forwardOrigin(target, r)
	if err != nil {
		http.Error(w, "origin fetch failed: "+err.Error(), http.StatusBadGateway)

		return
	}

	writeUpstream(w, upstream, "Bypass from kumo", 0)
}

// cachePolicyTTLs is a cache policy's [MinTTL, DefaultTTL, MaxTTL] in seconds.
type cachePolicyTTLs struct {
	min, def, max int64
}

// msgCachePolicyFallback is logged when the edge cannot use the TTLs of the
// behaviour's cache policy.
const msgCachePolicyFallback = "cloudfront edge: using the cache behavior's legacy TTL settings instead of its cache policy"

// cachePolicyFallback is a cache policy and the reason its TTLs cannot be
// used, the key of Service.loggedFallbacks.
type cachePolicyFallback struct {
	policyID, reason string
}

// edgeCacheConfig pulls the [MinTTL, DefaultTTL, MaxTTL] triple out of the
// matched cache behaviour. When the behaviour references a cache policy the
// TTLs come from that policy, as with CloudFront, and the legacy TTL fields
// are not used; a managed policy whose TTLs AWS does not document, or a
// policy kumo cannot find, falls back to them, which is logged.
// Returns ok=false when the distribution has no behaviour for the request
// (terraform almost always configures one).
func (s *Service) edgeCacheConfig(ctx context.Context, behavior *DefaultCacheBehavior) (cache.DistributionConfig, bool) {
	if behavior == nil {
		return cache.DistributionConfig{}, false
	}

	if ttls, ok := s.cachePolicyTTLs(ctx, behavior.CachePolicyID); ok {
		return cache.DistributionConfig{
			MinTTL:      time.Duration(ttls.min) * time.Second,
			DefaultTTL:  time.Duration(ttls.def) * time.Second,
			MaxTTL:      time.Duration(ttls.max) * time.Second,
			CachePolicy: true,
		}, true
	}

	return cache.DistributionConfig{
		MinTTL:     time.Duration(behavior.MinTTL) * time.Second,
		DefaultTTL: time.Duration(behavior.DefaultTTL) * time.Second,
		MaxTTL:     time.Duration(behavior.MaxTTL) * time.Second,
	}, true
}

// cachePolicyTTLs looks up the TTLs of a managed or custom cache policy.
func (s *Service) cachePolicyTTLs(ctx context.Context, id string) (cachePolicyTTLs, bool) {
	if id == "" {
		return cachePolicyTTLs{}, false
	}

	if managed, ok := managedCachePolicies[id]; ok {
		if managed.ttls == nil {
			s.warnCachePolicyFallback(id, "managed policy TTLs are not documented", "name", managed.name)

			return cachePolicyTTLs{}, false
		}

		return *managed.ttls, true
	}

	policy, err := s.storage.GetCachePolicy(ctx, id)
	if err != nil {
		// CreateDistribution and UpdateDistribution reject an unknown
		// policy and DeleteCachePolicy one in use, so a missing policy
		// comes from a distribution persisted before those checks.
		var cfErr *Error
		if errors.As(err, &cfErr) && cfErr.Code == errNoSuchCachePolicy {
			s.warnCachePolicyFallback(id, "cache policy not found")
		} else {
			// A failed lookup is logged every time: unlike the cases
			// above it says nothing lasting about the policy, and logging
			// it once would hide a recurrence. The in-memory storage
			// never fails this way.
			slog.Error(msgCachePolicyFallback, "cachePolicyId", id, "error", err)
		}

		return cachePolicyTTLs{}, false
	}

	return policy.Config.ttls(), true
}

// warnCachePolicyFallback logs a fallback once per cache policy and reason.
// The lookup runs before every cache lookup, hits included, and a policy
// that is missing or has no documented TTLs stays that way, so repeating the
// warning on every request would only flood the log.
func (s *Service) warnCachePolicyFallback(id, reason string, args ...any) {
	if _, logged := s.loggedFallbacks.LoadOrStore(cachePolicyFallback{policyID: id, reason: reason}, struct{}{}); logged {
		return
	}

	slog.Warn(msgCachePolicyFallback, append([]any{"cachePolicyId", id, "reason", reason}, args...)...)
}

// upstreamTarget is where an origin request goes and how the edge signs it.
type upstreamTarget struct {
	url     string
	signing *originSigning
	// client sends the request; nil means originClient.
	client *http.Client
	// forwards limits what of the viewer's request the origin gets; nil sends
	// no cookie or Authorization.
	forwards *originForwarding
}

// originTransport holds the connections to origins.
var originTransport = httpclient.NewTransport()

// originClient sends origin requests that name no client of their own.
var originClient = &http.Client{Transport: originTransport}

// resolveUpstream picks the origin the matched behaviour points at, builds
// its URL and decides whether the edge signs the request. A Lambda origin
// behind an origin access control is reached with the edge's SigV4
// signature, which needs the viewer's payload hash when there is a body.
// Returns ok=false after writing the error response.
func (s *Service) resolveUpstream(w http.ResponseWriter, r *http.Request, dist *Distribution, behavior *DefaultCacheBehavior) (upstreamTarget, bool) {
	origin, ok := selectOrigin(dist, behavior)
	if !ok {
		http.Error(w, "distribution has no usable origin", http.StatusServiceUnavailable)

		return upstreamTarget{}, false
	}

	forwards := s.originForwarding(r.Context(), behavior)
	query := originQuery(r.URL.RawQuery, forwards.queryStrings, requiresSigning(behavior))

	// The path reaches the origin encoded as the cache key has it, so that a %3F
	// or %23 in it does not start a query or a fragment.
	matchViewer(&origin, r, behavior)
	path := (&url.URL{Path: r.PathValue("path")}).EscapedPath()

	originURL, ok := edgeOriginURL(&origin, path, query)
	if !ok {
		http.Error(w, "distribution has no usable origin", http.StatusServiceUnavailable)

		return upstreamTarget{}, false
	}

	signing, err := s.resolveSigning(r.Context(), &origin, forwards.authorization)
	if err != nil && !errors.Is(err, errNotSigned) {
		http.Error(w, "origin signing failed: "+err.Error(), http.StatusBadGateway)

		return upstreamTarget{}, false
	}

	if signing != nil && signing.requiresPayloadHash(r) {
		writeForbidden(w)

		return upstreamTarget{}, false
	}

	return upstreamTarget{url: originURL, signing: signing, forwards: &forwards}, true
}

// edgeOriginURL builds the upstream URL for the request on the origin the
// matched behaviour selected (see selectOrigin).
//
// Two origin shapes are honoured:
//
//   - **CustomOriginConfig**: arbitrary HTTP(S) origin.
//     `<scheme>://<DomainName>[:<HTTPPort>]<OriginPath>/<path>`. When the
//     DomainName is a host kumo serves itself (a Lambda function URL or an
//     execute-api endpoint, see kumoHostedOrigin) the request is sent to
//     kumo's own listener with that Host header, so no DNS is needed.
//   - **S3OriginConfig**: an AWS S3 bucket. The DomainName is the
//     virtual-hosted bucket DNS name (e.g.
//     `mybucket.s3.us-east-1.amazonaws.com`). At the edge we extract
//     the bucket name and target kumo's own S3 service in path-style
//     so the proxy stays inside this kumo (no real AWS round-trip).
//     The S3 base URL is kumo's own base URL (see localBackendURL).
func edgeOriginURL(o *Origin, path, rawQuery string) (string, bool) {
	var (
		full string
		ok   bool
	)

	switch {
	case o.S3OriginConfig != nil:
		full, ok = s3OriginURL(o, path)
		if !ok {
			return "", false
		}
	case o.CustomOriginConfig != nil:
		full = customOriginURL(o, path)
	default:
		// No config block — assume HTTPS to the bare DomainName.
		full = schemeHTTPS + "://" + o.DomainName + o.OriginPath + "/" + path
	}

	if rawQuery != "" {
		full += "?" + rawQuery
	}

	return full, true
}

// selectOrigin returns the origin pinned by the matched behaviour's
// TargetOriginID, falling back to the first origin when the ID doesn't match.
func selectOrigin(dist *Distribution, behavior *DefaultCacheBehavior) (Origin, bool) {
	if dist.DistributionConfig == nil || dist.DistributionConfig.Origins == nil {
		return Origin{}, false
	}

	origins := dist.DistributionConfig.Origins.Items
	if len(origins) == 0 {
		return Origin{}, false
	}

	if behavior != nil && behavior.TargetOriginID != "" {
		for _, o := range origins {
			if o.ID == behavior.TargetOriginID {
				return o, true
			}
		}
	}

	return origins[0], true
}

// customOriginURL builds the URL for an HTTP(S) custom origin.
func customOriginURL(o *Origin, path string) string {
	scheme := schemeHTTPS
	host := o.DomainName

	if o.CustomOriginConfig != nil {
		switch o.CustomOriginConfig.OriginProtocolPolicy {
		case originPolicyHTTP, originPolicyMatchViewer:
			scheme = schemeHTTP

			if port := o.CustomOriginConfig.HTTPPort; port > 0 && port != 80 {
				host = o.DomainName + ":" + strconv.Itoa(port)
			}
		case originPolicyHTTPS:
			if port := o.CustomOriginConfig.HTTPSPort; port > 0 && port != 443 {
				host = o.DomainName + ":" + strconv.Itoa(port)
			}
		}
	}

	return scheme + "://" + host + o.OriginPath + "/" + path
}

// s3OriginURL points the request at kumo's own S3 service in
// path-style so the edge proxy stays in-process. Bucket name comes
// from the DomainName's leftmost label; everything to the right of
// the first dot is discarded.
//
// Example:
//
//	DomainName = "mybucket.s3.us-east-1.amazonaws.com"
//	  → bucket = "mybucket"
//	  → URL    = "<KUMO_S3_BACKEND>/mybucket<OriginPath>/<path>"
//
// Returns ok=false when the bucket can't be derived.
func s3OriginURL(o *Origin, path string) (string, bool) {
	bucket := s3BucketFromDomain(o.DomainName)
	if bucket == "" {
		return "", false
	}

	return localBackendURL() + "/" + bucket + o.OriginPath + "/" + path, true
}

// localBackendURL is kumo's own base URL, used for origins kumo serves itself
// (S3 buckets, Lambda function URLs, execute-api endpoints). KUMO_S3_BACKEND
// keeps its historical precedence; otherwise the address kumo listens on
// decides, as for the other services' self-calls.
func localBackendURL() string {
	if base := os.Getenv("KUMO_S3_BACKEND"); base != "" {
		return strings.TrimRight(base, "/")
	}

	return service.BaseURL()
}

// kumoHostedOrigin reports whether a custom origin's domain is a host kumo
// serves itself: a Lambda function URL (`<url-id>.lambda-url.<...>`) or an
// execute-api endpoint (`<api-id>.execute-api.<...>`), as recognised by the
// router. The edge can reach those through kumo's own listener.
func kumoHostedOrigin(host string) bool {
	if _, ok := vhost.FunctionURLID(host); ok {
		return true
	}

	_, ok := vhost.ExecuteAPIID(host)

	return ok
}

// redirectToLocalBackend keeps the origin's Host header, as CloudFront does,
// but connects to kumo's own listener because nothing resolves the origin
// domain locally.
func redirectToLocalBackend(req *http.Request, originHost string) error {
	backend, err := url.Parse(localBackendURL())
	if err != nil {
		return fmt.Errorf("parse kumo base URL: %w", err)
	}

	req.Host = originHost
	req.URL.Scheme = backend.Scheme
	req.URL.Host = backend.Host

	return nil
}

// s3BucketFromDomain extracts the bucket name from a virtual-hosted
// S3 DomainName. Accepts forms like
// `<bucket>.s3.amazonaws.com`, `<bucket>.s3.<region>.amazonaws.com`,
// `<bucket>.s3-<region>.amazonaws.com`. Returns "" when the input
// isn't recognisably an S3 host.
func s3BucketFromDomain(domain string) string {
	// A bucket name may hold dots, so the endpoint starts at its last label
	// that begins an S3 host.
	end := max(strings.LastIndex(domain, ".s3."), strings.LastIndex(domain, ".s3-"))
	if end <= 0 {
		return ""
	}

	return domain[:end]
}

// originResponse is the buffered subset of an http.Response that the
// edge handler needs after fetchOrigin returns. Returning a struct
// instead of *http.Response keeps the body lifecycle entirely inside
// fetchOrigin, so bodyclose / lostcancel linters stay happy.
type originResponse struct {
	StatusCode int
	Header     http.Header
	Body       []byte
}

// fetchOrigin sends a body-less request upstream (GET/HEAD) and
// returns the buffered response. We need the body twice (once to
// serve, once to cache), so it's read into memory here.
func fetchOrigin(target upstreamTarget, r *http.Request) (*originResponse, error) {
	return originRequest(target, r, http.NoBody)
}

// forwardOrigin proxies a non-cacheable request (PUT/POST/DELETE/PATCH)
// with its body intact. The cache is not consulted.
func forwardOrigin(target upstreamTarget, r *http.Request) (*originResponse, error) {
	return originRequest(target, r, r.Body)
}

// revalidateOrigin sends a body-less GET/HEAD with the supplied
// conditional headers, which may be none, in place of the viewer's. Used for
// stale-entry refresh; if the origin returns 304 the cache extends the
// existing entry, otherwise it replaces it.
func revalidateOrigin(target upstreamTarget, r *http.Request, conditional http.Header) (*originResponse, error) {
	clone := r.Clone(r.Context())

	// Drop client-supplied conditionals so the cache's own validators
	// drive the revalidation. RFC 9111 §4.3.1 sees these as the
	// cache's responsibility.
	clone.Header.Del("If-None-Match")
	clone.Header.Del("If-Modified-Since")

	for k, vs := range conditional {
		for _, v := range vs {
			clone.Header.Set(k, v)
		}
	}

	return originRequest(target, clone, http.NoBody)
}

// originRequest is the shared upstream request path used by both
// fetchOrigin and forwardOrigin.
func originRequest(target upstreamTarget, r *http.Request, reqBody io.Reader) (*originResponse, error) {
	parsed, err := url.Parse(target.url)
	if err != nil {
		return nil, fmt.Errorf("parse origin URL: %w", err)
	}

	req, err := http.NewRequestWithContext(r.Context(), r.Method, parsed.String(), reqBody)
	if err != nil {
		return nil, fmt.Errorf("build origin request: %w", err)
	}

	if kumoHostedOrigin(parsed.Host) {
		if err := redirectToLocalBackend(req, parsed.Host); err != nil {
			return nil, err
		}
	}

	// Apart from the hop-by-hop ones, and cookies and Authorization that the
	// behavior leaves out, all request headers are forwarded. CloudFront
	// forwards fewer; kumo stays permissive so that the test surface (Test-ID /
	// Req-Num / If-Modified-Since / Cache-Control / etc) reaches the origin
	// verbatim.
	for k, vs := range r.Header {
		if isHopByHopHeader(k) {
			continue
		}

		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}

	forwards := cmp.Or(target.forwards, &originForwarding{})
	forwards.filterRequest(req.Method, req.Header)

	if target.signing != nil {
		if err := target.signing.sign(req, r, reqBody != http.NoBody && r.ContentLength != 0); err != nil {
			return nil, err
		}
	}

	client := originClient
	if target.client != nil {
		client = target.client
	}

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("origin Do: %w", err)
	}

	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read origin body: %w", err)
	}

	header := resp.Header.Clone()
	if !forwards.forwardsCookies() {
		header.Del("Set-Cookie")
	}

	return &originResponse{StatusCode: resp.StatusCode, Header: header, Body: body}, nil
}

// storeIfCacheable evaluates the response against the cache rules and
// persists it as a variant of the (distId, base) bucket.
func storeIfCacheable(c *edgeCache, distID, base string, r *http.Request, resp *originResponse, cfg cache.DistributionConfig) {
	if cache.VaryDisablesCache(resp.Header) {
		return
	}

	cacheable, _ := cache.IsCacheable(resp.Header, resp.StatusCode)
	if !cacheable {
		return
	}

	now := time.Now()
	ttl := cache.EffectiveTTL(resp.Header, cfg, now)

	if ttl == 0 {
		return
	}

	storeCacheEntry(c, distID, base, r, resp, ttl, now, false)
}

func storeEdgeResponse(c *edgeCache, distID, base string, r *http.Request, resp *originResponse, cfg cache.DistributionConfig, dist *Distribution) {
	if resp.StatusCode >= http.StatusBadRequest && resp.StatusCode < 600 {
		now := time.Now()
		ttl, cacheable := errorResponseCacheTTL(dist, resp.StatusCode, resp.Header, cfg, now)

		if !cacheable || ttl == 0 || cache.VaryDisablesCache(resp.Header) {
			return
		}

		storeCacheEntry(c, distID, base, r, resp, ttl, now, true)

		return
	}

	storeIfCacheable(c, distID, base, r, resp, cfg)
}

func storeIfCacheableWithMinimumTTL(c *edgeCache, distID, base string, r *http.Request, resp *originResponse, cfg cache.DistributionConfig, minimumTTL time.Duration) {
	if cache.VaryDisablesCache(resp.Header) {
		return
	}

	cacheable, _ := cache.IsCacheable(resp.Header, resp.StatusCode)
	if !cacheable && minimumTTL <= 0 {
		return
	}

	now := time.Now()
	ttl := cache.EffectiveTTL(resp.Header, cfg, now)

	if minimumTTL > ttl {
		ttl = minimumTTL
	}

	if ttl <= 0 {
		return
	}

	storeCacheEntry(c, distID, base, r, resp, ttl, now, false)
}

func storeCacheEntry(c *edgeCache, distID, base string, r *http.Request, resp *originResponse, ttl time.Duration, now time.Time, errorResponse bool) {
	// A 206 or 304 answers one viewer's Range or If-* headers, not a later
	// request for the object.
	if resp.StatusCode == http.StatusPartialContent || resp.StatusCode == http.StatusNotModified {
		return
	}

	vary := cache.VaryHeaders(resp.Header)
	values := make(map[string]string, len(vary))

	for _, name := range vary {
		values[name] = r.Header.Get(name)
	}

	stale := cache.ReadStaleDirectives(resp.Header)
	c.store(distID, base, &cacheEntry{
		StatusCode:           resp.StatusCode,
		Header:               resp.Header.Clone(),
		Body:                 append([]byte(nil), resp.Body...),
		StoredAt:             now,
		InitialAge:           cache.InitialAge(resp.Header),
		TTL:                  ttl,
		ErrorResponse:        errorResponse,
		StaleWhileRevalidate: stale.StaleWhileRevalidate,
		StaleIfError:         stale.StaleIfError,
		HasStaleIfError:      stale.HasStaleIfError,
		Vary:                 vary,
		VaryValues:           values,
	})
}

// writeUpstream copies the upstream response body verbatim to the
// client, tagging it with the chosen X-Cache marker.
func writeUpstream(w http.ResponseWriter, resp *originResponse, cacheTag string, age time.Duration) {
	for k, vs := range resp.Header {
		for _, v := range vs {
			w.Header().Add(k, v)
		}
	}

	w.Header().Set(headerXCache, cacheTag)

	if age > 0 {
		w.Header().Set("Age", strconv.FormatInt(int64(age.Seconds()), 10))
	}

	w.WriteHeader(resp.StatusCode)
	_, _ = w.Write(resp.Body)
}
