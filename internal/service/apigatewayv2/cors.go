package apigatewayv2

import (
	"fmt"
	"maps"
	"net/http"
	"strconv"
	"strings"
)

// CORS of HTTP APIs: with a configuration, API Gateway answers preflight
// requests itself and sets the CORS headers of integration responses.
// https://docs.aws.amazon.com/apigateway/latest/developerguide/http-api-cors.html
const (
	headerOrigin           = "Origin"
	headerRequestMethod    = "Access-Control-Request-Method"
	headerAllowOrigin      = "Access-Control-Allow-Origin"
	headerAllowMethods     = "Access-Control-Allow-Methods"
	headerAllowHeaders     = "Access-Control-Allow-Headers"
	headerAllowCredentials = "Access-Control-Allow-Credentials"
	headerExposeHeaders    = "Access-Control-Expose-Headers"
	headerMaxAge           = "Access-Control-Max-Age"
	corsHeaderPrefix       = "Access-Control-"

	// authorizationTypeNone is the authorization type of a route that requires
	// no authorization.
	authorizationTypeNone = "NONE"
)

// isPreflight reports whether the request is a CORS preflight.
func isPreflight(r *http.Request) bool {
	return r.Method == http.MethodOptions &&
		r.Header.Get(headerOrigin) != "" && r.Header.Get(headerRequestMethod) != ""
}

// answerPreflight answers a preflight of an API with a CORS configuration, and
// reports whether it did. The request goes to the route it matched instead when
// that route names OPTIONS, or requires authorization, which a preflight does
// not carry.
func answerPreflight(w http.ResponseWriter, r *http.Request, cors *Cors, route *Route) bool {
	if cors == nil || !isPreflight(r) {
		return false
	}

	if route != nil {
		method, _, _ := splitRouteKey(route.RouteKey)
		authorized := route.AuthorizationType != "" && route.AuthorizationType != authorizationTypeNone

		if method == http.MethodOptions || authorized {
			return false
		}
	}

	cors.writePreflight(w, r.Header.Get(headerOrigin))

	return true
}

// allowedOrigin returns the Access-Control-Allow-Origin for origin, or "" when
// it is not allowed. An allowed origin ending in "*" allows what begins with the
// rest of it, as "https://*" does.
func (c *Cors) allowedOrigin(origin string) string {
	if origin == "" {
		return ""
	}

	for _, allowed := range c.AllowOrigins {
		if allowed == "*" {
			return "*"
		}

		prefix, wildcard := strings.CutSuffix(allowed, "*")
		if allowed == origin || wildcard && strings.HasPrefix(origin, prefix) {
			return origin
		}
	}

	return ""
}

// originHeaders returns the CORS headers common to every response to origin,
// none when it is not allowed.
func (c *Cors) originHeaders(origin string) http.Header {
	headers := http.Header{}

	if allowed := c.allowedOrigin(origin); allowed != "" {
		headers.Set(headerAllowOrigin, allowed)

		if c.AllowCredentials {
			headers.Set(headerAllowCredentials, "true")
		}
	}

	return headers
}

// writePreflight answers a preflight request from origin.
func (c *Cors) writePreflight(w http.ResponseWriter, origin string) {
	headers := c.originHeaders(origin)

	if len(headers) > 0 {
		setList(headers, headerAllowMethods, c.AllowMethods)
		setList(headers, headerAllowHeaders, c.AllowHeaders)

		if c.MaxAge > 0 {
			headers.Set(headerMaxAge, strconv.Itoa(int(c.MaxAge)))
		}
	}

	maps.Copy(w.Header(), headers)
	w.WriteHeader(http.StatusNoContent)
}

// wrap returns a writer that replaces the CORS headers of an integration's
// response with those of the configuration. Without a configuration, c is nil
// and w is returned.
func (c *Cors) wrap(w http.ResponseWriter, origin string) http.ResponseWriter {
	if c == nil {
		return w
	}

	headers := c.originHeaders(origin)
	if len(headers) > 0 {
		setList(headers, headerExposeHeaders, c.ExposeHeaders)
	}

	return &corsWriter{ResponseWriter: w, headers: headers}
}

// setList sets the header to the values joined by commas, if there are any.
func setList(headers http.Header, name string, values []string) {
	if len(values) > 0 {
		headers.Set(name, strings.Join(values, ","))
	}
}

// corsWriter writes a response with the CORS headers of the API.
type corsWriter struct {
	http.ResponseWriter
	headers     http.Header
	wroteHeader bool
}

// WriteHeader replaces the CORS headers and sends the response header.
func (w *corsWriter) WriteHeader(status int) {
	header := w.Header()

	for name := range header {
		if strings.HasPrefix(name, corsHeaderPrefix) {
			header.Del(name)
		}
	}

	maps.Copy(header, w.headers)

	w.wroteHeader = true
	w.ResponseWriter.WriteHeader(status)
}

// Write sends the response header first, if it has not been sent.
func (w *corsWriter) Write(p []byte) (int, error) {
	if !w.wroteHeader {
		w.WriteHeader(http.StatusOK)
	}

	n, err := w.ResponseWriter.Write(p)
	if err != nil {
		return n, fmt.Errorf("write response: %w", err)
	}

	return n, nil
}
