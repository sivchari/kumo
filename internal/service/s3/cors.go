package s3

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
)

const (
	errCodeAccessForbidden = "AccessForbidden"
	msgCORSNotEnabled      = "CORSResponse: CORS is not enabled for this bucket."
	msgCORSNotAllowed      = "CORSResponse: This CORS request is not allowed. This is usually because the evaluation of " +
		"Origin, request method / Access-Control-Request-Method or Access-Control-Request-Headers are not allowed " +
		"by the resource's CORS spec."
	msgCORSNoOrigin = "Insufficient information. Origin request header needed."
)

// withCORS returns handler with the headers the CORS rules of the bucket give
// the origin of a request, on its errors as well.
func (s *Service) withCORS(handler http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if origin := r.Header.Get("Origin"); origin != "" {
			rules := s.storage.GetCORSRules(r.Context(), r.PathValue("bucket"))
			if rule := findCORSRule(rules, origin, r.Method, nil); rule != nil {
				writeCORSHeaders(w.Header(), rule, origin)
			}
		}

		handler(w, r)
	}
}

// HandleCORSPreflight answers an OPTIONS request from the CORS rules of the
// bucket. A browser does not sign it.
func (s *Service) HandleCORSPreflight(w http.ResponseWriter, r *http.Request) {
	bucket := r.PathValue("bucket")

	origin := r.Header.Get("Origin")
	if origin == "" {
		writeS3Error(w, r, "BadRequest", msgCORSNoOrigin, http.StatusBadRequest)

		return
	}

	if !s.requireBucket(w, r, bucket) {
		return
	}

	rules := s.storage.GetCORSRules(r.Context(), bucket)
	if len(rules) == 0 {
		writeS3Error(w, r, errCodeAccessForbidden, msgCORSNotEnabled, http.StatusForbidden)

		return
	}

	var headers []string

	for name := range strings.SplitSeq(r.Header.Get("Access-Control-Request-Headers"), ",") {
		if name = strings.TrimSpace(name); name != "" {
			headers = append(headers, name)
		}
	}

	rule := findCORSRule(rules, origin, r.Header.Get("Access-Control-Request-Method"), headers)
	if rule == nil {
		writeS3Error(w, r, errCodeAccessForbidden, msgCORSNotAllowed, http.StatusForbidden)

		return
	}

	writeCORSHeaders(w.Header(), rule, origin)

	// Only what was asked for is named: a browser does not read a wildcard such
	// as x-amz-* in this header.
	if len(headers) > 0 {
		w.Header().Set("Access-Control-Allow-Headers", strings.Join(headers, ", "))
	}

	w.WriteHeader(http.StatusOK)
}

// findCORSRule returns the first rule that allows method and every one of
// headers from origin, or nil.
func findCORSRule(rules []CORSRule, origin, method string, headers []string) *CORSRule {
	for i := range rules {
		rule := &rules[i]
		allowsOrigin := slices.ContainsFunc(rule.AllowedOrigins, func(pattern string) bool {
			return matchesCORSPattern(pattern, origin)
		})
		allowsMethod := slices.ContainsFunc(rule.AllowedMethods, func(allowed string) bool {
			return strings.EqualFold(allowed, method)
		})

		if allowsOrigin && allowsMethod && allowsHeaders(rule.AllowedHeaders, headers) {
			return rule
		}
	}

	return nil
}

// allowsHeaders reports whether each of headers matches one of patterns,
// whatever its case.
func allowsHeaders(patterns, headers []string) bool {
	return !slices.ContainsFunc(headers, func(header string) bool {
		return !slices.ContainsFunc(patterns, func(pattern string) bool {
			return matchesCORSPattern(strings.ToLower(pattern), strings.ToLower(header))
		})
	})
}

// matchesCORSPattern reports whether value matches pattern, in which one "*"
// stands for any run of characters.
func matchesCORSPattern(pattern, value string) bool {
	prefix, suffix, wildcard := strings.Cut(pattern, "*")
	if !wildcard {
		return pattern == value
	}

	return len(value) >= len(prefix)+len(suffix) && strings.HasPrefix(value, prefix) && strings.HasSuffix(value, suffix)
}

// writeCORSHeaders sets the headers with which rule shares a response with
// origin.
func writeCORSHeaders(header http.Header, rule *CORSRule, origin string) {
	header.Set("Access-Control-Allow-Origin", origin)
	header.Set("Access-Control-Allow-Methods", strings.Join(rule.AllowedMethods, ", "))

	if len(rule.ExposeHeaders) > 0 {
		header.Set("Access-Control-Expose-Headers", strings.Join(rule.ExposeHeaders, ", "))
	}

	if rule.MaxAgeSeconds > 0 {
		header.Set("Access-Control-Max-Age", strconv.Itoa(rule.MaxAgeSeconds))
	}
}
