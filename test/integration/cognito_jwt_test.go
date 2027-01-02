//go:build integration

package integration

import (
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cognitoidentityprovider"
	"github.com/aws/aws-sdk-go-v2/service/cognitoidentityprovider/types"
)

// cognitoJWK is one key of a pool's published JWK Set.
type cognitoJWK struct {
	Kty string `json:"kty"`
	Use string `json:"use"`
	Alg string `json:"alg"`
	Kid string `json:"kid"`
	N   string `json:"n"`
	E   string `json:"e"`
}

// fetchJWKS gets the key that a pool publishes, and reports false without one.
func fetchJWKS(t *testing.T, userPoolID string) (cognitoJWK, *rsa.PublicKey, bool) {
	t.Helper()

	url := testEndpoint() + "/" + userPoolID + "/.well-known/jwks.json"

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, http.NoBody)
	if err != nil {
		t.Fatal(err)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()

	var set struct {
		Keys []cognitoJWK `json:"keys"`
	}

	if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&set) != nil || len(set.Keys) != 1 {
		return cognitoJWK{}, nil, false
	}

	key := set.Keys[0]

	n, nErr := base64.RawURLEncoding.DecodeString(key.N)
	e, eErr := base64.RawURLEncoding.DecodeString(key.E)

	if nErr != nil || eErr != nil {
		t.Fatalf("JWK is not base64url: n %v, e %v", nErr, eErr)
	}

	return key, &rsa.PublicKey{N: new(big.Int).SetBytes(n), E: int(new(big.Int).SetBytes(e).Int64())}, true
}

// fetchDiscovery gets the OpenID Connect discovery document of an issuer, and
// returns nil when it serves none.
func fetchDiscovery(t *testing.T, issuer string) map[string]any {
	t.Helper()

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, issuer+"/.well-known/openid-configuration", http.NoBody)
	if err != nil {
		t.Fatal(err)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()

	var document map[string]any
	if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&document) != nil {
		return nil
	}

	return document
}

// verifyJWT checks a token against the published key as an authorizer does, and
// returns its claims.
func verifyJWT(t *testing.T, token, kid string, public *rsa.PublicKey) map[string]any {
	t.Helper()

	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		t.Fatalf("token is not a JWT: %q", token)
	}

	segments := make([][]byte, len(parts))

	for i, part := range parts {
		segment, err := base64.RawURLEncoding.DecodeString(part)
		if err != nil {
			t.Fatalf("segment %d is not base64url: %v", i, err)
		}

		segments[i] = segment
	}

	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(public, crypto.SHA256, sum[:], segments[2]); err != nil {
		t.Fatalf("the published key does not verify the token: %v", err)
	}

	var header, claims map[string]any
	if err := json.Unmarshal(segments[0], &header); err != nil {
		t.Fatal(err)
	}

	if err := json.Unmarshal(segments[1], &claims); err != nil {
		t.Fatal(err)
	}

	if header["alg"] != "RS256" || header["kid"] != kid {
		t.Errorf("header = %v, want RS256 and kid %s", header, kid)
	}

	return claims
}

// assertClaims checks the claims that say whose a token is, and that it was
// issued just now for lifetime seconds.
func assertClaims(t *testing.T, token string, claims map[string]any, lifetime float64, want map[string]string) {
	t.Helper()

	for name, value := range want {
		if claims[name] != value {
			t.Errorf("%s claim %s = %v, want %s", token, name, claims[name], value)
		}
	}

	issued, _ := claims["iat"].(float64)
	expires, _ := claims["exp"].(float64)

	if age := time.Since(time.Unix(int64(issued), 0)); age < -time.Minute || age > time.Minute {
		t.Errorf("%s was issued at %v, want now", token, claims["iat"])
	}

	if expires-issued != lifetime {
		t.Errorf("%s lives %v seconds, want %v", token, expires-issued, lifetime)
	}
}

func TestCognito_Tokens(t *testing.T) {
	client := newCognitoClient(t)
	ctx := t.Context()
	poolID := createCognitoPool(t, client, &cognitoidentityprovider.CreateUserPoolInput{})

	const username, email, phone = "jwtuser", "jwtuser@example.com", "+15550001234"

	createCognitoUser(t, client, poolID, username, "email", email, "phone_number", phone)
	confirmCognitoUser(t, client, poolID, username)

	user, err := client.AdminGetUser(ctx, &cognitoidentityprovider.AdminGetUserInput{
		UserPoolId: aws.String(poolID), Username: aws.String(username),
	})
	if err != nil {
		t.Fatal(err)
	}

	sub := attributeMap(user.UserAttributes)["sub"]

	// The key is published before anyone has signed in.
	key, public, ok := fetchJWKS(t, poolID)
	if !ok {
		t.Fatal("the pool publishes no key")
	}

	if key.Kty != "RSA" || key.Use != "sig" || key.Alg != "RS256" {
		t.Errorf("JWK = %+v, want an RS256 signing key", key)
	}

	settings, err := client.CreateUserPoolClient(ctx, &cognitoidentityprovider.CreateUserPoolClientInput{
		UserPoolId: aws.String(poolID), ClientName: aws.String("jwt-client"),
		AccessTokenValidity: aws.Int32(30), IdTokenValidity: aws.Int32(45),
		TokenValidityUnits: &types.TokenValidityUnitsType{
			AccessToken: types.TimeUnitsTypeMinutes, IdToken: types.TimeUnitsTypeMinutes,
		},
		ExplicitAuthFlows: []types.ExplicitAuthFlowsType{
			types.ExplicitAuthFlowsTypeAllowUserPasswordAuth, types.ExplicitAuthFlowsTypeAllowAdminUserPasswordAuth,
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	clientID := aws.ToString(settings.UserPoolClient.ClientId)

	signedIn, err := signInCognitoUser(ctx, client, clientID, username, cognitoPassword)
	if err != nil {
		t.Fatal(err)
	}

	asAdmin := func(clientID string) *types.AuthenticationResultType {
		t.Helper()

		out, err := client.AdminInitiateAuth(ctx, &cognitoidentityprovider.AdminInitiateAuthInput{
			UserPoolId: aws.String(poolID), ClientId: aws.String(clientID), AuthFlow: types.AuthFlowTypeAdminUserPasswordAuth,
			AuthParameters: map[string]string{"USERNAME": username, "PASSWORD": cognitoPassword},
		})
		if err != nil {
			t.Fatal(err)
		}

		return out.AuthenticationResult
	}

	issuer := testEndpoint() + "/" + poolID

	// A library that knows only the issuer of a token finds the key from it.
	discovery := fetchDiscovery(t, issuer)
	if discovery["issuer"] != issuer || discovery["jwks_uri"] != issuer+"/.well-known/jwks.json" {
		t.Errorf("openid-configuration = %v, want the issuer %s and its JWKS", discovery, issuer)
	}

	// Cognito's client IDs are letters and digits only.
	if strings.Trim(clientID, "abcdefghijklmnopqrstuvwxyz0123456789") != "" {
		t.Errorf("client ID %s has more than letters and digits", clientID)
	}

	for flow, result := range map[string]*types.AuthenticationResultType{
		"InitiateAuth": signedIn.AuthenticationResult, "AdminInitiateAuth": asAdmin(clientID),
	} {
		if result.ExpiresIn != 30*60 || aws.ToString(result.TokenType) != "Bearer" || aws.ToString(result.RefreshToken) == "" {
			t.Errorf("%s: ExpiresIn = %d, TokenType = %s, refresh token %q", flow,
				result.ExpiresIn, aws.ToString(result.TokenType), aws.ToString(result.RefreshToken))
		}

		id := verifyJWT(t, aws.ToString(result.IdToken), key.Kid, public)
		assertClaims(t, flow+" ID token", id, 45*60, map[string]string{
			"sub": sub, "aud": clientID, "iss": issuer, "token_use": "id",
			"cognito:username": username, "email": email, "phone_number": phone,
		})

		assertClaims(t, flow+" access token", verifyJWT(t, aws.ToString(result.AccessToken), key.Kid, public), 30*60, map[string]string{
			"sub": sub, "client_id": clientID, "iss": issuer, "token_use": "access",
			"username": username, "scope": "aws.cognito.signin.user.admin",
		})
	}

	// A client that says nothing gets tokens of an hour.
	result := asAdmin(createCognitoClientID(t, client, poolID))
	for token, value := range map[string]*string{"default ID token": result.IdToken, "default access token": result.AccessToken} {
		assertClaims(t, token, verifyJWT(t, aws.ToString(value), key.Kid, public), 60*60, nil)
	}

	if _, _, ok := fetchJWKS(t, testRegion()+"_missing"); ok {
		t.Error("a pool that does not exist publishes a key")
	}
}
