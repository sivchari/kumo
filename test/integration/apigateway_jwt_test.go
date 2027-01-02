//go:build integration

package integration

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/apigateway"
	apigatewaytypes "github.com/aws/aws-sdk-go-v2/service/apigateway/types"
	"github.com/aws/aws-sdk-go-v2/service/apigatewayv2"
	apigatewayv2types "github.com/aws/aws-sdk-go-v2/service/apigatewayv2/types"
	"github.com/aws/aws-sdk-go-v2/service/cognitoidentityprovider"
	"github.com/aws/aws-sdk-go-v2/service/cognitoidentityprovider/types"
)

// signedInUser is a user of a kumo user pool and the tokens it was issued.
type signedInUser struct {
	poolID, clientID, issuer string
	idToken, accessToken     string
}

// signIn creates a user pool with an app client and a user, and signs the user
// in.
func signIn(t *testing.T, name string) signedInUser {
	t.Helper()

	client := newCognitoClient(t)

	pool, err := client.CreateUserPool(t.Context(), &cognitoidentityprovider.CreateUserPoolInput{
		PoolName: aws.String(name),
	})
	if err != nil {
		t.Fatalf("CreateUserPool: %v", err)
	}

	user := signedInUser{poolID: aws.ToString(pool.UserPool.Id)}

	// The pool leaves the ListUserPools golden as it found it.
	t.Cleanup(func() {
		_, _ = client.DeleteUserPool(context.Background(), &cognitoidentityprovider.DeleteUserPoolInput{
			UserPoolId: aws.String(user.poolID),
		})
	})

	app, err := client.CreateUserPoolClient(t.Context(), &cognitoidentityprovider.CreateUserPoolClientInput{
		UserPoolId: aws.String(user.poolID), ClientName: aws.String(name),
		ExplicitAuthFlows: []types.ExplicitAuthFlowsType{types.ExplicitAuthFlowsTypeAllowUserPasswordAuth},
	})
	if err != nil {
		t.Fatalf("CreateUserPoolClient: %v", err)
	}

	user.clientID = aws.ToString(app.UserPoolClient.ClientId)
	signUpAndConfirm(t, client, user.clientID, name, "Password123!", name+"@example.com")

	auth, err := client.InitiateAuth(t.Context(), &cognitoidentityprovider.InitiateAuthInput{
		ClientId: aws.String(user.clientID), AuthFlow: types.AuthFlowTypeUserPasswordAuth,
		AuthParameters: map[string]string{"USERNAME": name, "PASSWORD": "Password123!"},
	})
	if err != nil {
		t.Fatalf("InitiateAuth: %v", err)
	}

	user.idToken = aws.ToString(auth.AuthenticationResult.IdToken)
	user.accessToken = aws.ToString(auth.AuthenticationResult.AccessToken)
	user.issuer, _ = decodeJWTSegment(t, user.idToken, 1)["iss"].(string)

	return user
}

// forgedJWT returns the claims of token signed with a key of the test's own,
// under the same header: only the signer differs.
func forgedJWT(t *testing.T, token string) string {
	t.Helper()

	return signedJWT(t, newRSAKey(t), decodeJWTSegment(t, token, 0), decodeJWTSegment(t, token, 1))
}

func newRSAKey(t *testing.T) *rsa.PrivateKey {
	t.Helper()

	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}

	return key
}

// signedJWT returns an RS256 token of header and claims signed with key.
func signedJWT(t *testing.T, key *rsa.PrivateKey, header, claims map[string]any) string {
	t.Helper()

	segments := make([]string, 0, 3)

	for _, segment := range []map[string]any{header, claims} {
		data, err := json.Marshal(segment)
		if err != nil {
			t.Fatalf("marshal token: %v", err)
		}

		segments = append(segments, base64.RawURLEncoding.EncodeToString(data))
	}

	sum := sha256.Sum256([]byte(strings.Join(segments, ".")))

	signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
	if err != nil {
		t.Fatalf("sign token: %v", err)
	}

	return strings.Join(append(segments, base64.RawURLEncoding.EncodeToString(signature)), ".")
}

// cognitoAPI wires GET /items/{id} behind a COGNITO_USER_POOLS authorizer of
// user's pool, requiring one of scopes, and returns the API id.
func cognitoAPI(t *testing.T, user signedInUser, scopes ...string) string {
	t.Helper()

	return authorizedAPI(t, executeAPIClient(t), "COGNITO_USER_POOLS", scopes, &apigateway.CreateAuthorizerInput{
		Type:         apigatewaytypes.AuthorizerTypeCognitoUserPools,
		ProviderARNs: []string{"arn:aws:cognito-idp:us-east-1:000000000000:userpool/" + user.poolID},
	})
}

// requireCognitoStatuses calls the API with each Authorization header and checks
// the status.
func requireCognitoStatuses(t *testing.T, apiID string, auth map[string]string, want map[string]int) {
	t.Helper()

	for name, header := range auth {
		if status, _ := authorizerContextOf(t, apiID, header); status != want[name] {
			t.Errorf("%s = %d, want %d", name, status, want[name])
		}
	}
}

// Without authorization scopes a method takes an ID token of its user pools.
// https://docs.aws.amazon.com/apigateway/latest/developerguide/apigateway-enable-cognito-user-pool.html
func TestExecuteAPIAuthorizer_Cognito(t *testing.T) {
	user := signIn(t, "executeapi-cognito")
	apiID := cognitoAPI(t, user)

	const ok, refused = http.StatusOK, http.StatusUnauthorized

	requireCognitoStatuses(t, apiID,
		map[string]string{
			"no token": "", "no JWT": "token", "forged token": forgedJWT(t, user.idToken),
			"another pool": signIn(t, "executeapi-cognito-other").idToken, "access token": user.accessToken,
			"ID token": user.idToken, "Bearer ID token": "Bearer " + user.idToken,
		},
		map[string]int{
			"no token": refused, "no JWT": refused, "forged token": refused, "another pool": refused,
			"access token": refused, "ID token": ok, "Bearer ID token": ok,
		},
	)

	_, authorized := authorizerContextOf(t, apiID, user.idToken)
	if claims, _ := authorized["claims"].(map[string]any); claims["cognito:username"] != "executeapi-cognito" {
		t.Errorf("requestContext.authorizer = %v, want the claims of the token", authorized)
	}
}

// With authorization scopes a method takes an access token with one of them.
func TestExecuteAPIAuthorizer_CognitoScopes(t *testing.T) {
	user := signIn(t, "executeapi-cognito-scopes")
	auth := map[string]string{"ID token": user.idToken, "access token": user.accessToken}

	requireCognitoStatuses(t, cognitoAPI(t, user, "aws.cognito.signin.user.admin"), auth,
		map[string]int{"ID token": http.StatusUnauthorized, "access token": http.StatusOK})
	requireCognitoStatuses(t, cognitoAPI(t, user, "items/read"), auth,
		map[string]int{"ID token": http.StatusUnauthorized, "access token": http.StatusUnauthorized})
}

// jwtProtectedAPI wires GET /me behind a JWT authorizer of the issuer and
// returns the API id.
func jwtProtectedAPI(t *testing.T, issuer, audience string) string {
	t.Helper()

	client := executeAPIV2Client(t)
	apiID := createHTTPAPI(t, client, "executeapi-v2-signature")

	authorizer, err := client.CreateAuthorizer(t.Context(), &apigatewayv2.CreateAuthorizerInput{
		ApiId: apiID, Name: aws.String("jwt"), AuthorizerType: apigatewayv2types.AuthorizerTypeJwt,
		IdentitySource:   []string{"$request.header.Authorization"},
		JwtConfiguration: &apigatewayv2types.JWTConfiguration{Audience: []string{audience}, Issuer: aws.String(issuer)},
	})
	if err != nil {
		t.Fatalf("CreateAuthorizer: %v", err)
	}

	fn := lambdaBackend(t, "executeapi-v2-signature", lambdaAnswer(`{"statusCode":200}`))
	httpRoute(t, client, &apigatewayv2.CreateRouteInput{
		ApiId: apiID, RouteKey: aws.String("GET /me"), Target: aws.String(httpIntegration(t, client, apiID, fn)),
		AuthorizationType: apigatewayv2types.AuthorizationTypeJwt, AuthorizerId: authorizer.AuthorizerId,
	})
	httpStage(t, client, apiID, "$default", nil)

	return *apiID
}

// requireTokenStatuses calls GET /me with each token and checks the status.
func requireTokenStatuses(t *testing.T, apiID string, tokens map[string]string, want map[string]int) {
	t.Helper()

	for name, token := range tokens {
		resp, body := invokeAPI(t, http.MethodGet, apiID, "/me", "", http.Header{"Authorization": {token}})
		if resp.StatusCode != want[name] {
			t.Errorf("%s token = %d %q, want %d", name, resp.StatusCode, body, want[name])
		}
	}
}

// The signature of a token of kumo's own Cognito is checked.
func TestExecuteAPIV2_JWTSignatureOfCognito(t *testing.T) {
	user := signIn(t, "executeapi-v2-signature")
	apiID := jwtProtectedAPI(t, user.issuer, user.clientID)

	requireTokenStatuses(t, apiID,
		map[string]string{
			"issued": user.idToken, "forged": forgedJWT(t, user.idToken),
			"unsigned": unsignedJWT(t, decodeJWTSegment(t, user.idToken, 1)),
		},
		map[string]int{"issued": http.StatusOK, "forged": http.StatusUnauthorized, "unsigned": http.StatusUnauthorized},
	)
}

// localIssuer serves the keys of key, as "k1", the way an OpenID provider on
// this machine does: a discovery document names where they are.
func localIssuer(t *testing.T, key *rsa.PrivateKey) string {
	t.Helper()

	server := httptest.NewServer(nil)
	t.Cleanup(server.Close)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{"jwks_uri": server.URL + "/keys"})
	})
	mux.HandleFunc("GET /keys", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{{
			"kty": "RSA", "kid": "k1",
			"n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()),
			"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes()),
		}}})
	})
	server.Config.Handler = mux

	return server.URL
}

// So is the signature of a token of an issuer whose keys this machine serves.
func TestExecuteAPIV2_JWTSignatureOfLocalIssuer(t *testing.T) {
	key := newRSAKey(t)
	issuer := localIssuer(t, key)
	apiID := jwtProtectedAPI(t, issuer, "web")

	header := map[string]any{"alg": "RS256", "kid": "k1"}
	claims := map[string]any{"iss": issuer, "aud": "web", "exp": int64(4102444800)}
	token := signedJWT(t, key, header, claims)

	requireTokenStatuses(t, apiID,
		map[string]string{"issued": token, "forged": forgedJWT(t, token), "unsigned": unsignedJWT(t, claims)},
		map[string]int{"issued": http.StatusOK, "forged": http.StatusUnauthorized, "unsigned": http.StatusUnauthorized},
	)
}
