package cloudfront

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

// The settings below follow
// https://docs.aws.amazon.com/AmazonCloudFront/latest/DeveloperGuide/understanding-the-cache-key.html
// and, for the legacy ForwardedValues, the pages on caching based on query
// strings, cookies and request headers.

// signingQueryParameters are the query strings of a signed URL. A behavior
// that requires signing removes them before it caches.
var signingQueryParameters = []string{"Expires", "Key-Pair-Id", "Policy", "Signature", "Hash-Algorithm"}

// keySelection is which of a request's query strings or cookies are in the
// cache key.
type keySelection struct {
	behavior string // one of the cachePolicyBehavior values
	names    []string
}

// includes reports whether the selection takes name, with match deciding
// whether a listed name covers it.
func (s keySelection) includes(name string, match func(listed, name string) bool) bool {
	switch s.behavior {
	case cachePolicyBehaviorAll:
		return true
	case cachePolicyBehaviorWhitelist, cachePolicyBehaviorAllExcept:
		listed := slices.ContainsFunc(s.names, func(l string) bool { return match(l, name) })

		return listed == (s.behavior == cachePolicyBehaviorWhitelist)
	}

	return false
}

// cacheKeySettings is what a cache behavior puts in the cache key besides the
// method and the path.
type cacheKeySettings struct {
	queryStrings keySelection
	cookies      keySelection
	headers      []string
	// everyHeader marks ForwardedValues that forward all headers, which
	// CloudFront does not cache.
	everyHeader bool
	// gzip and brotli put the normalized Accept-Encoding in the key.
	gzip, brotli bool
	signed       bool
}

// cacheKeySettings returns what behavior puts in the cache key: its cache
// policy's settings, or else its ForwardedValues.
func (s *Service) cacheKeySettings(ctx context.Context, behavior *DefaultCacheBehavior) cacheKeySettings {
	settings, ok := s.policyKeySettings(ctx, behavior.CachePolicyID)
	if !ok {
		settings = forwardedKeySettings(behavior.ForwardedValues)
	}

	settings.signed = requiresSigning(behavior)

	return settings
}

// policyKeySettings returns the key settings of a managed or custom cache
// policy, and false when kumo does not know them.
func (s *Service) policyKeySettings(ctx context.Context, id string) (cacheKeySettings, bool) {
	if id == "" {
		return cacheKeySettings{}, false
	}

	if managed, ok := managedCachePolicies[id]; ok {
		if managed.key == nil {
			return cacheKeySettings{}, false
		}

		return *managed.key, true
	}

	// edgeCacheConfig already logs a policy that cannot be used.
	policy, err := s.storage.GetCachePolicy(ctx, id)
	if err != nil || policy.Config.Parameters == nil {
		return cacheKeySettings{}, false
	}

	return parametersKeySettings(policy.Config.Parameters), true
}

// parametersKeySettings converts a cache policy's
// ParametersInCacheKeyAndForwardedToOrigin.
func parametersKeySettings(p *CachePolicyParameters) cacheKeySettings {
	settings := cacheKeySettings{
		gzip:   p.EnableAcceptEncodingGzip != nil && *p.EnableAcceptEncodingGzip,
		brotli: p.EnableAcceptEncodingBrotli != nil && *p.EnableAcceptEncodingBrotli,
	}

	if h := p.HeadersConfig; h != nil && h.HeaderBehavior == cachePolicyBehaviorWhitelist {
		settings.headers = h.Headers.list()
	}

	if c := p.CookiesConfig; c != nil {
		settings.cookies = keySelection{behavior: c.CookieBehavior, names: c.Cookies.list()}
	}

	if q := p.QueryStringsConfig; q != nil {
		settings.queryStrings = keySelection{behavior: q.QueryStringBehavior, names: q.QueryStrings.list()}
	}

	return settings
}

// list returns the names of the list, none for a missing one.
func (n *CachePolicyNames) list() []string {
	if n == nil || n.Items == nil {
		return nil
	}

	return n.Items.Name
}

// forwardedKeySettings converts a behavior's legacy ForwardedValues. A
// behavior without them, which CloudFront would not accept without a cache
// policy either, keys on every query string.
func forwardedKeySettings(fv *ForwardedValues) cacheKeySettings {
	if fv == nil {
		return cacheKeySettings{queryStrings: keySelection{behavior: cachePolicyBehaviorAll}}
	}

	var settings cacheKeySettings

	if fv.QueryString {
		settings.queryStrings.behavior = cachePolicyBehaviorAll

		if keys := fv.QueryStringCacheKeys; keys != nil && len(keys.Items) > 0 {
			settings.queryStrings = keySelection{behavior: cachePolicyBehaviorWhitelist, names: keys.Items}
		}
	}

	if fv.Cookies != nil {
		settings.cookies.behavior = fv.Cookies.Forward

		if names := fv.Cookies.WhitelistedNames; names != nil {
			settings.cookies.names = names.Items
		}
	}

	if fv.Headers != nil {
		settings.headers = fv.Headers.Items
		settings.everyHeader = slices.Contains(fv.Headers.Items, "*")
	}

	return settings
}

// edgeObject is the part of a cache key that names the object: the escaped
// viewer path and the query string in the key. Invalidation paths are matched
// against it.
func edgeObject(path, query string) string {
	object := (&url.URL{Path: "/" + path}).EscapedPath()
	if query != "" {
		object += "?" + query
	}

	return object
}

// edgeCacheKey returns the key of r's response in its distribution's cache.
// path is the viewer path without the distribution prefix. The key starts with
// the edgeObject; what else the settings select follows on lines of its own.
func edgeCacheKey(r *http.Request, path string, settings *cacheKeySettings) string {
	lines := []string{edgeObject(path, settings.query(r.URL.RawQuery)), r.Method}
	lines = append(lines, settings.headerLines(r)...)
	lines = append(lines, settings.cookieLines(r)...)

	if encoding := settings.acceptEncoding(r.Header); encoding != "" {
		lines = append(lines, "accept-encoding="+encoding)
	}

	return strings.Join(lines, "\n")
}

// query returns the pairs of a raw query string that are in the key, in the
// viewer's order, which CloudFront's key preserves.
func (s *cacheKeySettings) query(raw string) string {
	var kept []string

	for _, pair := range strings.Split(raw, "&") {
		name, _, _ := strings.Cut(pair, "=")
		if decoded, err := url.QueryUnescape(name); err == nil {
			name = decoded
		}

		signing := s.signed && slices.Contains(signingQueryParameters, name)

		if pair != "" && !signing && s.queryStrings.includes(name, func(listed, name string) bool { return listed == name }) {
			kept = append(kept, pair)
		}
	}

	return strings.Join(kept, "&")
}

// headerLines returns the selected headers that r has. Header names are
// case-insensitive and their order does not matter; values are compared as
// sent.
func (s *cacheKeySettings) headerLines(r *http.Request) []string {
	var lines []string

	for _, name := range s.headers {
		name = http.CanonicalHeaderKey(name)
		values := r.Header.Values(name)

		// net/http moves the Host header to Request.Host.
		if name == headerHost {
			values = []string{r.Host}
		}

		if len(values) > 0 {
			lines = append(lines, name+": "+strings.Join(values, ","))
		}
	}

	slices.Sort(lines)

	return lines
}

// cookieLines returns the selected cookies of r, sorted as CloudFront sorts
// them. Listed names may hold wildcards.
func (s *cacheKeySettings) cookieLines(r *http.Request) []string {
	var lines []string

	for _, cookie := range r.Cookies() {
		if s.cookies.includes(cookie.Name, matchPathPattern) {
			lines = append(lines, "cookie "+cookie.Name+"="+cookie.Value)
		}
	}

	slices.Sort(lines)

	return lines
}

// acceptEncoding returns Accept-Encoding normalized to the enabled encodings
// that the viewer supports: "br,gzip", "br", "gzip" or "".
func (s *cacheKeySettings) acceptEncoding(header http.Header) string {
	accepted := map[string]bool{}

	for _, value := range strings.Split(strings.Join(header.Values("Accept-Encoding"), ","), ",") {
		coding, _, _ := strings.Cut(value, ";")
		accepted[strings.ToLower(strings.TrimSpace(coding))] = true
	}

	var kept []string

	if s.brotli && accepted["br"] {
		kept = append(kept, "br")
	}

	if s.gzip && accepted["gzip"] {
		kept = append(kept, "gzip")
	}

	return strings.Join(kept, ",")
}
