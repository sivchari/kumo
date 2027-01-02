package apigatewayv2

import (
	"encoding/base64"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// testIssuer is not on this machine, so no keys are looked for.
const testIssuer = "https://issuer.example.com"

// buildTestJWT returns an unsigned token carrying claims.
func buildTestJWT(t *testing.T, claims map[string]any) string {
	t.Helper()

	payload, err := json.Marshal(claims)
	if err != nil {
		t.Fatalf("marshal claims: %v", err)
	}

	enc := base64.RawURLEncoding

	return enc.EncodeToString([]byte(`{"alg":"none"}`)) + "." + enc.EncodeToString(payload) + ".signature"
}

// testAuthorizer returns a JWT authorizer of testIssuer for the audiences web
// and cli, taking the token from identitySource.
func testAuthorizer(identitySource string) *Authorizer {
	return &Authorizer{
		AuthorizerType:   authorizerTypeJWT,
		IdentitySource:   []string{identitySource},
		JWTConfiguration: &JWTConfiguration{Issuer: testIssuer, Audience: []string{"web", "cli"}},
	}
}

// testClaims returns the claims of a token testAuthorizer accepts, changed by
// change; a nil value removes the claim.
func testClaims(change map[string]any) map[string]any {
	claims := map[string]any{"iss": testIssuer, claimAud: "web", claimExp: time.Now().Add(time.Hour).Unix()}
	maps.Copy(claims, change)
	maps.DeleteFunc(claims, func(_ string, v any) bool { return v == nil })

	return claims
}

// https://docs.aws.amazon.com/apigateway/latest/developerguide/http-api-jwt-authorizer.html
func TestAuthorizeJWT(t *testing.T) {
	t.Parallel()

	// web and cli are the audiences the authorizer accepts, other is not one.
	const web, cli, other = "web", "cli", "other"

	authorizer := testAuthorizer("$request.header.Authorization")
	custom := testAuthorizer("$request.header.X-Token")
	query := testAuthorizer("$request.querystring.access_token")
	future := time.Now().Add(time.Hour).Unix()

	for name, tt := range map[string]struct {
		authorizer *Authorizer
		header     string // carries the token, Authorization when empty
		change     map[string]any
		bare       bool // the token is sent without "Bearer "
		rejected   bool
	}{
		"valid":                           {},
		"without Bearer":                  {bare: true},
		"from the query string":           {authorizer: query, header: "X-Unused"},
		"not valid yet":                   {change: map[string]any{"nbf": future}, rejected: true},
		"issued in the future":            {change: map[string]any{"iat": future}, rejected: true},
		"already valid":                   {change: map[string]any{"nbf": 1, "iat": 1}},
		"second audience":                 {change: map[string]any{claimAud: cli}},
		"audience list":                   {change: map[string]any{claimAud: []string{other, cli}}},
		"client_id without aud":           {change: map[string]any{claimAud: nil, "client_id": web}},
		"another header":                  {authorizer: custom, header: "X-Token"},
		"expired":                         {change: map[string]any{claimExp: time.Now().Add(-time.Minute).Unix()}, rejected: true},
		"no expiry":                       {change: map[string]any{claimExp: nil}, rejected: true},
		"another issuer":                  {change: map[string]any{"iss": "http://localhost/other"}, rejected: true},
		"another audience":                {change: map[string]any{claimAud: other}, rejected: true},
		"aud decides even with client_id": {change: map[string]any{claimAud: other, "client_id": web}, rejected: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			use, header := authorizer, "Authorization"
			if tt.authorizer != nil {
				use, header = tt.authorizer, tt.header
			}

			token := buildTestJWT(t, testClaims(tt.change))
			r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/?access_token="+token, http.NoBody)

			if !tt.bare {
				token = "Bearer " + token
			}

			r.Header.Set(header, token)

			if _, ok := authorizeJWT(r, use); ok == tt.rejected {
				t.Errorf("authorizeJWT accepted = %v, want %v", ok, !tt.rejected)
			}
		})
	}
}
