package cloudfront

import (
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
)

// responseHeadersWriter applies a response headers policy to a response as it
// is sent, so that the cache keeps the origin's headers.
//
// https://docs.aws.amazon.com/AmazonCloudFront/latest/DeveloperGuide/understanding-response-headers-policies.html
type responseHeadersWriter struct {
	http.ResponseWriter

	request *http.Request
	config  ResponseHeadersPolicyConfig
	applied bool
}

// applyResponseHeadersPolicy returns a writer that applies the policy of the
// behavior serving r, or w when it has none.
func (s *Service) applyResponseHeadersPolicy(w http.ResponseWriter, r *http.Request, dist *Distribution) http.ResponseWriter {
	behavior := resolveBehavior(dist, r.PathValue("path"))
	if behavior == nil || behavior.ResponseHeadersPolicyID == "" {
		return w
	}

	policy, err := s.storage.GetResponseHeadersPolicy(r.Context(), behavior.ResponseHeadersPolicyID)
	if err != nil {
		return w
	}

	return &responseHeadersWriter{ResponseWriter: w, request: r, config: policy.Config}
}

// WriteHeader applies the policy and sends the headers.
func (w *responseHeadersWriter) WriteHeader(status int) {
	w.apply()
	w.ResponseWriter.WriteHeader(status)
}

// Write applies the policy first when the headers are not sent yet.
func (w *responseHeadersWriter) Write(body []byte) (int, error) {
	w.apply()

	n, err := w.ResponseWriter.Write(body)
	if err != nil {
		return n, fmt.Errorf("write response: %w", err)
	}

	return n, nil
}

func (w *responseHeadersWriter) apply() {
	if w.applied {
		return
	}

	w.applied = true
	header := w.Header()

	// Removal comes first, so that a header the policy also adds stays.
	if remove := w.config.RemoveHeadersConfig; remove != nil && remove.Items != nil {
		for _, item := range remove.Items.ResponseHeadersPolicyRemoveHeader {
			header.Del(*item.Header)
		}
	}

	applyCORSHeaders(header, w.request, w.config.CorsConfig)
	applySecurityHeaders(header, w.config.SecurityHeadersConfig)

	if custom := w.config.CustomHeadersConfig; custom != nil && custom.Items != nil {
		for _, item := range custom.Items.ResponseHeadersPolicyCustomHeader {
			setPolicyHeader(header, *item.Header, *item.Value, item.Override)
		}
	}
}

// setPolicyHeader sets a header of the policy, unless the origin sent it and
// the policy does not override.
func setPolicyHeader(header http.Header, name, value string, override *bool) {
	if len(header.Values(name)) == 0 || (override != nil && *override) {
		header.Set(name, value)
	}
}

func applySecurityHeaders(header http.Header, security *ResponseHeadersPolicySecurityHeadersConfig) {
	if security == nil {
		return
	}

	if csp := security.ContentSecurityPolicy; csp != nil {
		setPolicyHeader(header, "Content-Security-Policy", *csp.ContentSecurityPolicy, csp.Override)
	}

	if options := security.ContentTypeOptions; options != nil {
		setPolicyHeader(header, "X-Content-Type-Options", "nosniff", options.Override)
	}

	if frame := security.FrameOptions; frame != nil {
		setPolicyHeader(header, "X-Frame-Options", frame.FrameOption, frame.Override)
	}

	if referrer := security.ReferrerPolicy; referrer != nil {
		setPolicyHeader(header, "Referrer-Policy", referrer.ReferrerPolicy, referrer.Override)
	}

	if hsts := security.StrictTransportSecurity; hsts != nil {
		value := "max-age=" + strconv.Itoa(int(*hsts.AccessControlMaxAgeSec))
		if hsts.IncludeSubdomains != nil && *hsts.IncludeSubdomains {
			value += "; includeSubDomains"
		}

		if hsts.Preload != nil && *hsts.Preload {
			value += "; preload"
		}

		setPolicyHeader(header, "Strict-Transport-Security", value, hsts.Override)
	}

	if xss := security.XSSProtection; xss != nil {
		setPolicyHeader(header, "X-XSS-Protection", xssProtection(xss), xss.Override)
	}
}

func xssProtection(xss *ResponseHeadersPolicyXSSProtection) string {
	switch {
	case !*xss.Protection:
		return "0"
	case xss.ModeBlock != nil && *xss.ModeBlock:
		return "1; mode=block"
	case xss.ReportURI != nil && *xss.ReportURI != "":
		return "1; report=" + *xss.ReportURI
	}

	return "1"
}

// applyCORSHeaders adds the CORS headers of the policy to the response to a
// CORS request from an allowed origin; the ones about methods, request headers
// and age go to preflight requests only. Without OriginOverride, any CORS
// header from the origin keeps all of the policy's out.
func applyCORSHeaders(header http.Header, r *http.Request, cors *ResponseHeadersPolicyCorsConfig) {
	origin := r.Header.Get("Origin")
	if cors == nil || origin == "" || cors.AccessControlAllowOrigins == nil || cors.AccessControlAllowOrigins.Items == nil {
		return
	}

	if (cors.OriginOverride == nil || !*cors.OriginOverride) && hasCORSHeader(header) {
		return
	}

	allowed, ok := allowedOrigin(cors.AccessControlAllowOrigins.Items.Origin, origin)
	if !ok {
		return
	}

	header.Set("Access-Control-Allow-Origin", allowed)

	if cors.AccessControlAllowCredentials != nil && *cors.AccessControlAllowCredentials {
		header.Set("Access-Control-Allow-Credentials", "true")
	}

	if expose := cors.AccessControlExposeHeaders; expose != nil && expose.Items != nil {
		header.Set("Access-Control-Expose-Headers", strings.Join(expose.Items.Header, ", "))
	}

	if r.Method == http.MethodOptions && r.Header.Get("Access-Control-Request-Method") != "" {
		applyPreflightHeaders(header, cors)
	}
}

func applyPreflightHeaders(header http.Header, cors *ResponseHeadersPolicyCorsConfig) {
	if methods := cors.AccessControlAllowMethods; methods != nil && methods.Items != nil {
		value := strings.Join(methods.Items.Method, ", ")
		if slices.Contains(methods.Items.Method, "ALL") {
			value = "DELETE, GET, HEAD, OPTIONS, PATCH, POST, PUT"
		}

		header.Set("Access-Control-Allow-Methods", value)
	}

	if headers := cors.AccessControlAllowHeaders; headers != nil && headers.Items != nil {
		header.Set("Access-Control-Allow-Headers", strings.Join(headers.Items.Header, ", "))
	}

	if cors.AccessControlMaxAgeSec != nil {
		header.Set("Access-Control-Max-Age", strconv.Itoa(int(*cors.AccessControlMaxAgeSec)))
	}
}

func hasCORSHeader(header http.Header) bool {
	for name := range header {
		if strings.HasPrefix(name, corsHeaderPrefix) {
			return true
		}
	}

	return false
}

// allowedOrigin returns the Access-Control-Allow-Origin for a request's
// origin: `*` when the list has it, or the origin when an entry matches it. An
// entry without a scheme is matched against the host.
func allowedOrigin(allowed []string, origin string) (string, bool) {
	if slices.Contains(allowed, "*") {
		return "*", true
	}

	_, host, _ := strings.Cut(origin, "://")

	for _, pattern := range allowed {
		target := host
		if strings.Contains(pattern, "://") {
			target = origin
		}

		if matchPathPattern(pattern, target) {
			return origin, true
		}
	}

	return "", false
}
