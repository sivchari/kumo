package cloudfront

import (
	"cmp"
	"iter"
	"net/http"
	"time"
)

// AWS-managed policies exist in every account without being created, so a
// distribution may reference them although kumo never stores them. Only the
// IDs AWS documents are listed; the name is kept for readers.
//
// References:
//   - https://docs.aws.amazon.com/AmazonCloudFront/latest/DeveloperGuide/using-managed-cache-policies.html
//   - https://docs.aws.amazon.com/AmazonCloudFront/latest/DeveloperGuide/using-managed-response-headers-policies.html
var (
	// useOriginCacheControlHeaders are the headers both
	// UseOriginCacheControlHeaders policies key on.
	useOriginCacheControlHeaders = []string{headerHost, "Origin", "X-HTTP-Method-Override", "X-HTTP-Method", "X-Method-Override"}

	everyName = keySelection{behavior: cachePolicyBehaviorAll}

	// managedCachePolicies keeps each policy's TTLs, in seconds, and cache
	// key settings in the same entry as its name. Both are nil for the
	// Amplify Hosting policies, whose settings are not documented.
	managedCachePolicies = map[string]managedCachePolicy{
		"2e54312d-136d-493c-8eb9-b001f22f67d2": {
			name: "Managed-Amplify", ttls: &cachePolicyTTLs{min: 2, def: 2, max: 600},
			key: &cacheKeySettings{
				headers:      []string{"Authorization", "CloudFront-Viewer-Country", headerHost},
				cookies:      everyName,
				queryStrings: everyName,
				gzip:         true,
				brotli:       true,
			},
		},
		"4135ea2d-6df8-44a3-9df3-4b5a84be39ad": {
			name: "Managed-CachingDisabled", ttls: &cachePolicyTTLs{min: 0, def: 0, max: 0},
			key: &cacheKeySettings{},
		},
		"658327ea-f89d-4fab-a63d-7e88639e58f6": {
			name: "Managed-CachingOptimized", ttls: &cachePolicyTTLs{min: 1, def: 86400, max: 31536000},
			key: &cacheKeySettings{gzip: true, brotli: true},
		},
		"b2884449-e4de-46a7-ac36-70bc7f1ddd6d": {
			name: "Managed-CachingOptimizedForUncompressedObjects", ttls: &cachePolicyTTLs{min: 1, def: 86400, max: 31536000},
			key: &cacheKeySettings{},
		},
		"08627262-05a9-4f76-9ded-b50ca2e3a84f": {
			name: "Managed-Elemental-MediaPackage", ttls: &cachePolicyTTLs{min: 0, def: 86400, max: 31536000},
			key: &cacheKeySettings{
				headers:      []string{"Origin"},
				queryStrings: keySelection{behavior: cachePolicyBehaviorWhitelist, names: []string{"aws.manifestfilter", "start", "end", "m"}},
				gzip:         true,
			},
		},
		"83da9c7e-98b4-4e11-a168-04f0df8e2c65": {
			name: "UseOriginCacheControlHeaders", ttls: &cachePolicyTTLs{min: 0, def: 0, max: 31536000},
			key: &cacheKeySettings{headers: useOriginCacheControlHeaders, cookies: everyName, gzip: true, brotli: true},
		},
		"4cc15a8a-d715-48a4-82b8-cc0b614638fe": {
			name: "UseOriginCacheControlHeaders-QueryStrings", ttls: &cachePolicyTTLs{min: 0, def: 0, max: 31536000},
			key: &cacheKeySettings{headers: useOriginCacheControlHeaders, cookies: everyName, queryStrings: everyName, gzip: true, brotli: true},
		},

		// AWS marks the Amplify Hosting policies as used by Amplify only.
		"4d1d2f1d-3a71-49ad-9e08-7ea5d843a556": {name: "Amplify-Default"},
		"a6bad946-36c3-4c33-aa98-362c74a7fb13": {name: "Amplify-DefaultNoCookies"},
		"1c6db51a-a33f-469a-8245-dae26771f530": {name: "Amplify-ImageOptimization"},
		"7e5fad67-ee98-4ad0-b05a-394999eefc1a": {name: "Amplify-StaticContent"},
	}

	// managedResponseHeadersPolicies holds the settings AWS lists for each
	// policy; what it does not list is left out.
	managedResponseHeadersPolicies = map[string]ResponseHeadersPolicyConfig{
		"5cc3b908-e619-4b99-88e5-2cf7f45965bd": {Name: "Managed-CORS-With-Preflight", CorsConfig: preflightCORS()},
		"e61eb60c-9c35-4d20-a928-2b84e02af89c": {Name: "Managed-CORS-and-SecurityHeadersPolicy", CorsConfig: simpleCORS(), SecurityHeadersConfig: managedSecurityHeaders()},
		"eaab4381-ed33-4a86-88ca-d9558dc6cd63": {Name: "Managed-CORS-with-preflight-and-SecurityHeadersPolicy", CorsConfig: preflightCORS(), SecurityHeadersConfig: managedSecurityHeaders()},
		"67f7725c-6f97-4210-82d7-5512b31e9d03": {Name: "Managed-SecurityHeadersPolicy", SecurityHeadersConfig: managedSecurityHeaders()},
		"60669652-455b-4ae9-85a4-c4c02393f86c": {Name: "Managed-SimpleCORS", CorsConfig: simpleCORS()},
	}

	// managedPolicyTime is the LastModifiedTime of the managed policies; AWS
	// does not document theirs.
	managedPolicyTime = time.Unix(0, 0).UTC()
)

func originList(names ...string) *ResponseHeadersPolicyOriginList {
	return &ResponseHeadersPolicyOriginList{Quantity: new(len(names)), Items: &ResponseHeadersPolicyOrigins{Origin: names}}
}

func simpleCORS() *ResponseHeadersPolicyCorsConfig {
	return &ResponseHeadersPolicyCorsConfig{
		AccessControlAllowCredentials: new(false),
		AccessControlAllowOrigins:     originList("*"),
		OriginOverride:                new(false),
	}
}

func preflightCORS() *ResponseHeadersPolicyCorsConfig {
	methods := []string{http.MethodDelete, http.MethodGet, http.MethodHead, http.MethodOptions, http.MethodPatch, http.MethodPost, http.MethodPut}
	cors := simpleCORS()
	cors.AccessControlAllowMethods = &ResponseHeadersPolicyMethodList{Quantity: new(len(methods)), Items: &ResponseHeadersPolicyMethods{Method: methods}}
	cors.AccessControlExposeHeaders = &ResponseHeadersPolicyHeaderList{Quantity: new(1), Items: &ResponseHeadersPolicyHeaders{Header: []string{"*"}}}

	return cors
}

func managedSecurityHeaders() *ResponseHeadersPolicySecurityHeadersConfig {
	return &ResponseHeadersPolicySecurityHeadersConfig{
		ContentTypeOptions:      &ResponseHeadersPolicyContentTypeOptions{Override: new(true)},
		FrameOptions:            &ResponseHeadersPolicyFrameOptions{FrameOption: "SAMEORIGIN", Override: new(false)},
		ReferrerPolicy:          &ResponseHeadersPolicyReferrerPolicy{ReferrerPolicy: "strict-origin-when-cross-origin", Override: new(false)},
		StrictTransportSecurity: &ResponseHeadersPolicyStrictTransportSecurity{AccessControlMaxAgeSec: new(int32(31536000)), Override: new(false)},
		XSSProtection:           &ResponseHeadersPolicyXSSProtection{Protection: new(true), ModeBlock: new(true), Override: new(false)},
	}
}

const (
	errIllegalUpdate = "IllegalUpdate"
	errIllegalDelete = "IllegalDelete"
)

// errManagedPolicy refuses a write to a managed policy.
func errManagedPolicy(code string) error {
	return &Error{Code: code, Message: "A managed policy cannot be changed or deleted."}
}

// listedPolicyType is the Type a list request reports for the policy.
func listedPolicyType(id string) string {
	_, cache := managedCachePolicies[id]
	if _, headers := managedResponseHeadersPolicies[id]; cache || headers {
		return cachePolicyTypeManaged
	}

	return cachePolicyTypeCustom
}

// listedPolicies returns the managed policies of a list request's Type, which
// takes both types when empty.
func listedPolicies[T any](policyType string, ids iter.Seq[string], byID func(string) (T, bool)) []T {
	var policies []T

	if policyType == cachePolicyTypeCustom {
		return policies
	}

	for id := range ids {
		if policy, ok := byID(id); ok {
			policies = append(policies, policy)
		}
	}

	return policies
}

// managedResponseHeadersPolicy returns the managed policy with the ID, which
// doubles as its ETag.
func managedResponseHeadersPolicy(id string) (*ResponseHeadersPolicy, bool) {
	config, ok := managedResponseHeadersPolicies[id]
	if !ok {
		return nil, false
	}

	return &ResponseHeadersPolicy{ID: id, ETag: id, LastModifiedTime: managedPolicyTime, Config: config}, true
}

// managedCachePolicyByID returns the managed policy with the ID, which doubles
// as its ETag. The Amplify Hosting policies, whose settings AWS does not
// document, are not returned.
func managedCachePolicyByID(id string) (*CachePolicy, bool) {
	managed, ok := managedCachePolicies[id]
	if !ok || managed.ttls == nil {
		return nil, false
	}

	headers := &CachePolicyHeadersConfig{HeaderBehavior: cachePolicyBehaviorNone}
	if len(managed.key.headers) > 0 {
		headers.HeaderBehavior, headers.Headers = cachePolicyBehaviorWhitelist, policyNames(managed.key.headers)
	}

	return &CachePolicy{ID: id, ETag: id, LastModifiedTime: managedPolicyTime, Config: CachePolicyConfig{
		Name:       managed.name,
		MinTTL:     new(managed.ttls.min),
		DefaultTTL: new(managed.ttls.def),
		MaxTTL:     new(managed.ttls.max),
		Parameters: &CachePolicyParameters{
			EnableAcceptEncodingGzip:   new(managed.key.gzip),
			EnableAcceptEncodingBrotli: new(managed.key.brotli),
			HeadersConfig:              headers,
			CookiesConfig: &CachePolicyCookiesConfig{
				CookieBehavior: cmp.Or(managed.key.cookies.behavior, cachePolicyBehaviorNone),
				Cookies:        policyNames(managed.key.cookies.names),
			},
			QueryStringsConfig: &CachePolicyQueryStrings{
				QueryStringBehavior: cmp.Or(managed.key.queryStrings.behavior, cachePolicyBehaviorNone),
				QueryStrings:        policyNames(managed.key.queryStrings.names),
			},
		},
	}}, true
}

func policyNames(names []string) *CachePolicyNames {
	if len(names) == 0 {
		return nil
	}

	return &CachePolicyNames{Quantity: new(len(names)), Items: &CachePolicyNameItems{Name: names}}
}

// managedCachePolicy is an entry of managedCachePolicies.
type managedCachePolicy struct {
	name string
	ttls *cachePolicyTTLs
	key  *cacheKeySettings
}
