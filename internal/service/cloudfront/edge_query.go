package cloudfront

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

// originRequestPoliciesWithoutQueryStrings are the managed origin request
// policies that keep query strings from the origin. See
// using-managed-origin-request-policies in the CloudFront developer guide.
var originRequestPoliciesWithoutQueryStrings = []string{
	"59781a5b-3903-41f3-afcb-af62929ccde1", // CORS-CustomOrigin
	"88a5eaf4-2fd4-4709-b370-b4c650ea3fcf", // CORS-S3Origin
	"bf0718e1-ba1e-49d1-88b1-f726733018ae", // HostHeaderOnly
	"acba4595-bd28-49b8-b9fe-13317c0390fa", // UserAgentRefererHeaders
}

// signedURLParams are the query strings of a signed URL, which CloudFront
// removes before it forwards a request.
var signedURLParams = []string{"Expires", "Signature", "Key-Pair-Id", "Policy", "Hash-Algorithm"}

// originQuery returns the query string of an origin request. An S3 origin gets
// only what the cache behavior forwards, as from CloudFront; other origins
// still get all of it. No origin gets the parameters of a signed URL.
func (s *Service) originQuery(r *http.Request, origin *Origin, behavior *DefaultCacheBehavior) string {
	forwards := everyQueryString
	if origin.S3OriginConfig != nil && behavior != nil {
		forwards = s.queryForwarding(r.Context(), behavior)
	}

	signed := requiresSigning(behavior)

	return filterQuery(r.URL.RawQuery, func(name string) bool {
		return forwards(name) && (!signed || !slices.Contains(signedURLParams, name))
	})
}

// filterQuery returns the pairs of a raw query string whose decoded name keep
// accepts, in their original order.
func filterQuery(raw string, keep func(name string) bool) string {
	var kept []string

	for pair := range strings.SplitSeq(raw, "&") {
		name, _, _ := strings.Cut(pair, "=")
		if decoded, err := url.QueryUnescape(name); err == nil {
			name = decoded
		}

		if pair != "" && keep(name) {
			kept = append(kept, pair)
		}
	}

	return strings.Join(kept, "&")
}

func everyQueryString(string) bool { return true }

func noQueryString(string) bool { return false }

// queryForwarding reports which query strings the behavior forwards: those of
// its cache and origin request policies, or else of ForwardedValues.
func (s *Service) queryForwarding(ctx context.Context, behavior *DefaultCacheBehavior) func(string) bool {
	if behavior.CachePolicyID == "" {
		if behavior.ForwardedValues != nil && behavior.ForwardedValues.QueryString {
			return everyQueryString
		}

		return noQueryString
	}

	// kumo keeps no origin request policies, so it cannot tell what an unknown
	// one leaves out.
	if id := behavior.OriginRequestPolicyID; id != "" && !slices.Contains(originRequestPoliciesWithoutQueryStrings, id) {
		return everyQueryString
	}

	return s.cachePolicyQueryStrings(ctx, behavior.CachePolicyID)
}

// cachePolicyQueryStrings reports which query strings a cache policy takes into
// the cache key, and so forwards. A policy whose setting is not known takes all
// of them.
func (s *Service) cachePolicyQueryStrings(ctx context.Context, id string) func(string) bool {
	settings, ok := s.policyKeySettings(ctx, id)
	if !ok {
		return everyQueryString
	}

	return settings.queryStrings.has
}
