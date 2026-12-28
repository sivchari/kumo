package cloudfront

import "net/http"

const headerForwardedProto = "X-Forwarded-Proto"

const (
	viewerPolicyHTTPSOnly       = "https-only"
	viewerPolicyRedirectToHTTPS = "redirect-to-https"
)

// viewerUsesHTTPS reports whether the request counts as an HTTPS viewer's.
// kumo serves plain HTTP, so X-Forwarded-Proto, as a TLS-terminating proxy
// sets it, decides first. Without it, a behavior that CloudFront serves over
// HTTPS only is taken to have an HTTPS viewer.
func viewerUsesHTTPS(r *http.Request, behavior *DefaultCacheBehavior) bool {
	switch r.Header.Get(headerForwardedProto) {
	case schemeHTTPS:
		return true
	case schemeHTTP:
		return false
	}

	return r.TLS != nil || (behavior != nil &&
		(behavior.ViewerProtocolPolicy == viewerPolicyHTTPSOnly || behavior.ViewerProtocolPolicy == viewerPolicyRedirectToHTTPS))
}

// matchViewer resolves a match-viewer protocol policy to HTTPS for an HTTPS
// viewer; otherwise the policy stays, which customOriginURL reaches over HTTP.
// The origin must be the caller's copy: its configuration is replaced, since
// the distribution shares it.
func matchViewer(origin *Origin, r *http.Request, behavior *DefaultCacheBehavior) {
	config := origin.CustomOriginConfig
	if config == nil || config.OriginProtocolPolicy != originPolicyMatchViewer || !viewerUsesHTTPS(r, behavior) {
		return
	}

	resolved := *config
	resolved.OriginProtocolPolicy = originPolicyHTTPS
	origin.CustomOriginConfig = &resolved
}
