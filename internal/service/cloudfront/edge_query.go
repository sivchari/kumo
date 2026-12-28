package cloudfront

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

// The managed cache and origin request policies that keep query strings from
// the origin. See using-managed-cache-policies and
// using-managed-origin-request-policies in the CloudFront developer guide.
var (
	cachePoliciesWithoutQueryStrings = []string{
		"4135ea2d-6df8-44a3-9df3-4b5a84be39ad", // CachingDisabled
		"658327ea-f89d-4fab-a63d-7e88639e58f6", // CachingOptimized
		"b2884449-e4de-46a7-ac36-70bc7f1ddd6d", // CachingOptimizedForUncompressedObjects
		"83da9c7e-98b4-4e11-a168-04f0df8e2c65", // UseOriginCacheControlHeaders
	}
	originRequestPoliciesWithoutQueryStrings = []string{
		"59781a5b-3903-41f3-afcb-af62929ccde1", // CORS-CustomOrigin
		"88a5eaf4-2fd4-4709-b370-b4c650ea3fcf", // CORS-S3Origin
		"bf0718e1-ba1e-49d1-88b1-f726733018ae", // HostHeaderOnly
		"acba4595-bd28-49b8-b9fe-13317c0390fa", // UserAgentRefererHeaders
	}
)

// Elemental-MediaPackage, the managed cache policy that forwards a list.
const mediaPackageCachePolicyID = "08627262-05a9-4f76-9ded-b50ca2e3a84f"

var mediaPackageQueryStrings = []string{"aws.manifestfilter", "start", "end", "m"}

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

	var kept []string

	for pair := range strings.SplitSeq(r.URL.RawQuery, "&") {
		name, _, _ := strings.Cut(pair, "=")
		if decoded, err := url.QueryUnescape(name); err == nil {
			name = decoded
		}

		if pair != "" && forwards(name) && (!signed || !slices.Contains(signedURLParams, name)) {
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

// cachePolicyQueryStrings reports which query strings a cache policy forwards.
// A policy whose setting is not known forwards all of them.
func (s *Service) cachePolicyQueryStrings(ctx context.Context, id string) func(string) bool {
	switch {
	case slices.Contains(cachePoliciesWithoutQueryStrings, id):
		return noQueryString
	case id == mediaPackageCachePolicyID:
		return func(name string) bool { return slices.Contains(mediaPackageQueryStrings, name) }
	}

	if _, managed := managedCachePolicies[id]; managed {
		return everyQueryString
	}

	policy, err := s.storage.GetCachePolicy(ctx, id)
	if err != nil {
		return everyQueryString
	}

	if policy.Config.Parameters == nil || policy.Config.Parameters.QueryStringsConfig == nil {
		return noQueryString
	}

	config := policy.Config.Parameters.QueryStringsConfig

	var names []string
	if config.QueryStrings != nil && config.QueryStrings.Items != nil {
		names = config.QueryStrings.Items.Name
	}

	return func(name string) bool {
		switch config.QueryStringBehavior {
		case cachePolicyBehaviorAll:
			return true
		case cachePolicyBehaviorWhitelist:
			return slices.Contains(names, name)
		case cachePolicyBehaviorAllExcept:
			return !slices.Contains(names, name)
		default:
			return false
		}
	}
}
