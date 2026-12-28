package cloudfront

import (
	"context"
	"net/http"
	"slices"
	"strings"
)

// originForwarding is what of a viewer's request a cache behavior sends to the
// origin, as far as kumo limits it: other headers are all forwarded. The zero
// value sends no query string, cookie or Authorization.
type originForwarding struct {
	queryStrings keySelection
	cookies      keySelection
	// authorization keeps the viewer's Authorization on GET and HEAD, from
	// which CloudFront otherwise removes it. See
	// RequestAndResponseBehaviorCustomOrigin in the developer guide.
	authorization bool
}

var forwardsEverything = originForwarding{queryStrings: everyName, cookies: everyName, authorization: true}

// managedOriginRequestPolicies is what each managed origin request policy
// forwards besides the cache key. See
// using-managed-origin-request-policies in the CloudFront developer guide.
var managedOriginRequestPolicies = map[string]originForwarding{
	"216adef6-5c7f-47e4-b989-5492eafa07d3": forwardsEverything,        // AllViewer
	"33f36d7e-f396-46d9-90e0-52428a34d9dc": forwardsEverything,        // AllViewerAndCloudFrontHeaders-2022-06
	"b689b0a8-53d0-40ab-baf2-68738e2966ac": forwardsEverything,        // AllViewerExceptHostHeader
	"775133bc-15f2-49f9-abea-afb2e0bf67d2": {queryStrings: everyName}, // Elemental-MediaTailor-PersonalizedManifests
	"59781a5b-3903-41f3-afcb-af62929ccde1": {},                        // CORS-CustomOrigin
	"88a5eaf4-2fd4-4709-b370-b4c650ea3fcf": {},                        // CORS-S3Origin
	"bf0718e1-ba1e-49d1-88b1-f726733018ae": {},                        // HostHeaderOnly
	"acba4595-bd28-49b8-b9fe-13317c0390fa": {},                        // UserAgentRefererHeaders
}

// originForwarding returns what behavior sends to the origin: what is in the
// cache key, plus what its origin request policy adds. A nil behavior and an
// origin request policy kumo does not know forward everything, since kumo
// keeps no origin request policies.
func (s *Service) originForwarding(ctx context.Context, behavior *DefaultCacheBehavior) originForwarding {
	if behavior == nil {
		return forwardsEverything
	}

	key := s.cacheKeySettings(ctx, behavior)
	forwards := originForwarding{
		queryStrings:  key.queryStrings,
		cookies:       key.cookies,
		authorization: key.everyHeader || slices.ContainsFunc(key.headers, isAuthorization),
	}

	if behavior.CachePolicyID == "" {
		// ForwardedValues can forward every query string while only some of
		// them are in the key.
		if fv := behavior.ForwardedValues; fv != nil && fv.QueryString {
			forwards.queryStrings = everyName
		}

		return forwards
	}

	if behavior.OriginRequestPolicyID == "" {
		return forwards
	}

	added, ok := managedOriginRequestPolicies[behavior.OriginRequestPolicyID]
	if !ok {
		return forwardsEverything
	}

	if added.queryStrings.behavior == cachePolicyBehaviorAll {
		forwards.queryStrings = added.queryStrings
	}

	if added.cookies.behavior == cachePolicyBehaviorAll {
		forwards.cookies = added.cookies
	}

	forwards.authorization = forwards.authorization || added.authorization

	return forwards
}

func isAuthorization(header string) bool { return strings.EqualFold(header, headerAuthorization) }

// forwardsCookies reports whether any cookie reaches the origin. CloudFront
// removes Set-Cookie from the responses of a behavior that forwards none, so
// that its cache cannot replay one viewer's cookie to another. See Cookies in
// the developer guide.
func (f *originForwarding) forwardsCookies() bool {
	switch f.cookies.behavior {
	case cachePolicyBehaviorAll, cachePolicyBehaviorWhitelist, cachePolicyBehaviorAllExcept:
		return true
	}

	return false
}

// filterRequest removes from an origin request's headers the cookies and the
// Authorization that are not forwarded.
func (f *originForwarding) filterRequest(method string, header http.Header) {
	var kept []string

	for _, line := range header.Values("Cookie") {
		for pair := range strings.SplitSeq(line, ";") {
			pair = strings.TrimSpace(pair)
			name, _, _ := strings.Cut(pair, "=")

			if pair != "" && f.cookies.includes(strings.TrimSpace(name), matchPathPattern) {
				kept = append(kept, pair)
			}
		}
	}

	header.Del("Cookie")

	if len(kept) > 0 {
		header.Set("Cookie", strings.Join(kept, "; "))
	}

	if !f.authorization && (method == http.MethodGet || method == http.MethodHead) {
		header.Del(headerAuthorization)
	}
}
