package cloudfront

import (
	"net/http"
	"slices"
)

const headerForwardedProto = "X-Forwarded-Proto"

const (
	viewerPolicyHTTPSOnly       = "https-only"
	viewerPolicyRedirectToHTTPS = "redirect-to-https"
)

// applyDistributionSettings applies the settings of the distribution as a
// whole: a disabled one serves nothing, and a request for the root asks for
// the default root object, on which the behavior and the cache key then go.
// It returns false after writing the error response.
func applyDistributionSettings(w http.ResponseWriter, r *http.Request, config *DistributionConfig) bool {
	if config == nil {
		return true
	}

	if !config.Enabled {
		http.Error(w, "access denied: the distribution is disabled", http.StatusForbidden)

		return false
	}

	if config.DefaultRootObject != "" && r.PathValue("path") == "" {
		r.SetPathValue("path", config.DefaultRootObject)
	}

	return true
}

// allowViewer applies the behavior's viewer protocol policy and allowed
// methods, returning false after writing the response that refuses or
// redirects the request.
//
// https://docs.aws.amazon.com/AmazonCloudFront/latest/DeveloperGuide/using-https-viewers-to-cloudfront.html
func allowViewer(w http.ResponseWriter, r *http.Request, behavior *DefaultCacheBehavior) bool {
	if behavior == nil {
		return true
	}

	if !viewerUsesHTTPS(r, behavior) {
		switch behavior.ViewerProtocolPolicy {
		case viewerPolicyHTTPSOnly:
			http.Error(w, "access denied: this distribution serves HTTPS only", http.StatusForbidden)

			return false
		case viewerPolicyRedirectToHTTPS:
			redirectToHTTPS(w, r)

			return false
		}
	}

	allowed := defaultMethods()

	if behavior.AllowedMethods != nil && len(behavior.AllowedMethods.Items) > 0 {
		allowed = behavior.AllowedMethods.Items
	}

	if !slices.Contains(allowed, r.Method) {
		http.Error(w, "access denied: this distribution does not allow the request method", http.StatusForbidden)

		return false
	}

	return true
}

// redirectToHTTPS sends the viewer to the HTTPS URL of the request, keeping
// the method and body of one that is not a GET or HEAD, which needs HTTP/1.1.
func redirectToHTTPS(w http.ResponseWriter, r *http.Request) {
	status := http.StatusMovedPermanently

	if !isCacheableMethod(r.Method) {
		if !r.ProtoAtLeast(1, 1) {
			http.Error(w, "access denied: this distribution serves HTTPS only", http.StatusForbidden)

			return
		}

		status = http.StatusTemporaryRedirect
	}

	// The destination is the URL the viewer asked for, over HTTPS: its host is
	// the request's Host, as with CloudFront.
	w.Header().Set("Location", schemeHTTPS+"://"+r.Host+r.URL.RequestURI())
	w.WriteHeader(status)
}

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
