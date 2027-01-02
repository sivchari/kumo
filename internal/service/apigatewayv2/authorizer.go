package apigatewayv2

import (
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/sivchari/kumo/internal/service/execapi"
)

// authorizerTypeJWT is the authorization type of a route protected by a JWT
// authorizer.
const authorizerTypeJWT = "JWT"

// Registered JWT claim names used for authorizer validation, per "Control
// access to HTTP APIs with JWT authorizers in API Gateway":
// https://docs.aws.amazon.com/apigateway/latest/developerguide/http-api-jwt-authorizer.html
const (
	claimExp      = "exp"
	claimIss      = "iss"
	claimAud      = "aud"
	claimClientID = "client_id"
)

// Identity source expressions of a token.
const (
	identityHeader      = "$request.header."
	identityQueryString = "$request.querystring."
)

// authorizeJWT validates the token presented by the request against the
// route's JWT authorizer and, on success, returns the authorizer context to
// attach to the event's requestContext. ok is false when the request must be
// rejected with 401 Unauthorized.
//
// The signature is checked only when the issuer's keys are within reach, as
// execapi.JWT.SignatureAccepted describes.
func authorizeJWT(r *http.Request, authorizer *Authorizer) (*execapi.AuthorizerContext, bool) {
	token, ok := execapi.ParseJWT(requestToken(r, authorizer.IdentitySource))
	if !ok || !validateJWTClaims(token, authorizer.JWTConfiguration) {
		return nil, false
	}

	cfg := authorizer.JWTConfiguration
	if cfg != nil && !token.SignatureAccepted(r.Context(), cfg.Issuer) {
		return nil, false
	}

	return &execapi.AuthorizerContext{
		JWT: &execapi.JWTAuthorizerClaims{
			Claims: token.StringClaims(),
			Scopes: token.Scopes(),
		},
	}, true
}

// requestToken returns the token in the header or query parameter the identity
// source names, the Authorization header without one, and without the "Bearer "
// that may precede it.
func requestToken(r *http.Request, identitySource []string) string {
	value := r.Header.Get("Authorization")

	for _, source := range identitySource {
		if name, ok := strings.CutPrefix(source, identityHeader); ok {
			value = r.Header.Get(name)

			break
		}

		if name, ok := strings.CutPrefix(source, identityQueryString); ok {
			value = r.URL.Query().Get(name)

			break
		}
	}

	return strings.TrimPrefix(value, "Bearer ")
}

// validateJWTClaims checks the token's lifetime, and its iss and aud/client_id
// against the authorizer configuration.
func validateJWTClaims(token *execapi.JWT, cfg *JWTConfiguration) bool {
	if !token.Current(time.Now()) {
		return false
	}

	if cfg == nil {
		return true
	}

	if cfg.Issuer != "" && token.Claim(claimIss) != cfg.Issuer {
		return false
	}

	if len(cfg.Audience) > 0 && !audienceMatches(token, cfg.Audience) {
		return false
	}

	return true
}

// audienceMatches implements API Gateway's aud/client_id precedence: aud is
// checked when present (a string or an array of strings per RFC 7519);
// client_id is checked only when aud is absent.
func audienceMatches(token *execapi.JWT, audience []string) bool {
	if aud, ok := token.Claims[claimAud]; ok {
		return containsAny(audienceValues(aud), audience)
	}

	if clientID := token.Claim(claimClientID); clientID != "" {
		return containsAny([]string{clientID}, audience)
	}

	return false
}

// audienceValues normalizes the aud claim into a slice of strings.
func audienceValues(aud any) []string {
	switch v := aud.(type) {
	case string:
		return []string{v}
	case []any:
		values := make([]string, 0, len(v))

		for _, item := range v {
			if s, ok := item.(string); ok {
				values = append(values, s)
			}
		}

		return values
	default:
		return nil
	}
}

// containsAny reports whether any of values is present in allowed.
func containsAny(values, allowed []string) bool {
	return slices.ContainsFunc(values, func(v string) bool { return slices.Contains(allowed, v) })
}

// hasScope reports whether the token has one of the scopes a route requires, or
// the route requires none.
func hasScope(context *execapi.AuthorizerContext, required []string) bool {
	return len(required) == 0 || containsAny(required, context.JWT.Scopes)
}
