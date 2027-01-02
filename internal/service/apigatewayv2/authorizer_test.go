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

const testIssuer = "http://localhost/issuer"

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

// https://docs.aws.amazon.com/apigateway/latest/developerguide/http-api-jwt-authorizer.html
func TestAuthorizeJWT(t *testing.T) {
	t.Parallel()

	// web and cli are the audiences the authorizer accepts, other is not one.
	const web, cli, other = "web", "cli", "other"

	authorizer := &Authorizer{
		AuthorizerType:   authorizerTypeJWT,
		IdentitySource:   []string{"$request.header.Authorization"},
		JWTConfiguration: &JWTConfiguration{Issuer: testIssuer, Audience: []string{web, cli}},
	}
	custom := &Authorizer{
		IdentitySource:   []string{"$request.header.X-Token"},
		JWTConfiguration: authorizer.JWTConfiguration,
	}

	exp := time.Now().Add(time.Hour).Unix()

	// claims returns the claims of a token the authorizer accepts, changed by
	// change; a nil value removes the claim.
	claims := func(change map[string]any) map[string]any {
		out := map[string]any{"iss": testIssuer, claimAud: web, claimExp: exp}
		maps.Copy(out, change)
		maps.DeleteFunc(out, func(_ string, v any) bool { return v == nil })

		return out
	}

	for name, tt := range map[string]struct {
		authorizer *Authorizer
		header     string // carries the token, Authorization when empty
		change     map[string]any
		rejected   bool
	}{
		"valid":                           {},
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

			r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody)
			r.Header.Set(header, "Bearer "+buildTestJWT(t, claims(tt.change)))

			if _, ok := authorizeJWT(r, use); ok == tt.rejected {
				t.Errorf("authorizeJWT accepted = %v, want %v", ok, !tt.rejected)
			}
		})
	}
}
