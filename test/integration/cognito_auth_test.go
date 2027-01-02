//go:build integration

package integration

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cognitoidentityprovider"
	"github.com/aws/aws-sdk-go-v2/service/cognitoidentityprovider/types"
)

// tokenLifetime returns how long a token lives, in seconds.
func tokenLifetime(t *testing.T, token *string) float64 {
	t.Helper()

	claims := tokenClaims(t, token)
	issued, _ := claims["iat"].(float64)
	expires, _ := claims["exp"].(float64)

	return expires - issued
}

// tokenClaims returns the claims of a token without checking its signature,
// which TestCognito_Tokens does.
func tokenClaims(t *testing.T, token *string) map[string]any {
	t.Helper()

	parts := strings.Split(aws.ToString(token), ".")
	if len(parts) != 3 {
		t.Fatalf("token has %d parts", len(parts))
	}

	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		t.Fatal(err)
	}

	claims := map[string]any{}
	if err := json.Unmarshal(payload, &claims); err != nil {
		t.Fatal(err)
	}

	return claims
}

func TestCognito_TokenValidity(t *testing.T) {
	client := newCognitoClient(t)
	ctx := t.Context()
	poolID := createCognitoPool(t, client, &cognitoidentityprovider.CreateUserPoolInput{})
	createCognitoUser(t, client, poolID, "alice")
	confirmCognitoUser(t, client, poolID, "alice")

	create := func(input cognitoidentityprovider.CreateUserPoolClientInput) (*types.UserPoolClientType, error) {
		input.UserPoolId, input.ClientName = aws.String(poolID), aws.String("validity-client")
		input.ExplicitAuthFlows = []types.ExplicitAuthFlowsType{types.ExplicitAuthFlowsTypeAllowUserPasswordAuth}

		out, err := client.CreateUserPoolClient(ctx, &input)
		if err != nil {
			return nil, err
		}

		return out.UserPoolClient, nil
	}

	// The unit of the access and ID token validity is hours unless given.
	settings, err := create(cognitoidentityprovider.CreateUserPoolClientInput{
		AccessTokenValidity: aws.Int32(90), IdTokenValidity: aws.Int32(2),
		TokenValidityUnits: &types.TokenValidityUnitsType{AccessToken: types.TimeUnitsTypeMinutes},
	})
	if err != nil {
		t.Fatal(err)
	}

	if units := settings.TokenValidityUnits; units == nil || units.AccessToken != types.TimeUnitsTypeMinutes || units.IdToken != "" {
		t.Errorf("TokenValidityUnits = %+v, want the access token in minutes and nothing else", units)
	}

	out, err := signInCognitoUser(ctx, client, aws.ToString(settings.ClientId), "alice", cognitoPassword)
	if err != nil {
		t.Fatal(err)
	}

	result := out.AuthenticationResult
	if access, id := tokenLifetime(t, result.AccessToken), tokenLifetime(t, result.IdToken); result.ExpiresIn != 90*60 || access != 90*60 || id != 2*60*60 {
		t.Errorf("ExpiresIn = %d, access token %v s, ID token %v s, want 90 minutes, 90 minutes and 2 hours",
			result.ExpiresIn, access, id)
	}

	for name, refused := range map[string]cognitoidentityprovider.CreateUserPoolClientInput{
		"an access token of 2 days": {AccessTokenValidity: aws.Int32(48)},
		"an ID token of a minute": {
			IdTokenValidity: aws.Int32(1), TokenValidityUnits: &types.TokenValidityUnitsType{IdToken: types.TimeUnitsTypeMinutes},
		},
		"an unknown unit": {TokenValidityUnits: &types.TokenValidityUnitsType{RefreshToken: "weeks"}},
	} {
		if _, err := create(refused); err == nil {
			t.Errorf("CreateUserPoolClient took %s", name)
		}
	}
}

func TestCognito_AuthFlows(t *testing.T) {
	client := newCognitoClient(t)
	ctx := t.Context()
	poolID := createCognitoPool(t, client, &cognitoidentityprovider.CreateUserPoolInput{})
	createCognitoUser(t, client, poolID, "alice")
	confirmCognitoUser(t, client, poolID, "alice")

	create := func(flows ...types.ExplicitAuthFlowsType) string {
		t.Helper()

		out, err := client.CreateUserPoolClient(ctx, &cognitoidentityprovider.CreateUserPoolClientInput{
			UserPoolId: aws.String(poolID), ClientName: aws.String("flow-client"), ExplicitAuthFlows: flows,
		})
		if err != nil {
			t.Fatal(err)
		}

		return aws.ToString(out.UserPoolClient.ClientId)
	}

	parameters := map[string]string{"USERNAME": "alice", "PASSWORD": cognitoPassword}
	signIn := func(clientID string, flow types.AuthFlowType) error {
		_, err := client.InitiateAuth(ctx, &cognitoidentityprovider.InitiateAuthInput{
			ClientId: aws.String(clientID), AuthFlow: flow, AuthParameters: parameters,
		})

		return err
	}
	signInAsAdmin := func(clientID string, flow types.AuthFlowType) error {
		_, err := client.AdminInitiateAuth(ctx, &cognitoidentityprovider.AdminInitiateAuthInput{
			UserPoolId: aws.String(poolID), ClientId: aws.String(clientID), AuthFlow: flow, AuthParameters: parameters,
		})

		return err
	}

	// A client that names no flow takes no password.
	byDefault := create()
	every := create(types.ExplicitAuthFlowsTypeAllowUserPasswordAuth, types.ExplicitAuthFlowsTypeAllowAdminUserPasswordAuth)
	older := create(types.ExplicitAuthFlowsTypeUserPasswordAuth, types.ExplicitAuthFlowsTypeAdminNoSrpAuth)

	for _, err := range []error{
		signIn(older, types.AuthFlowTypeUserPasswordAuth),
		signInAsAdmin(older, types.AuthFlowTypeAdminNoSrpAuth),
		signInAsAdmin(every, types.AuthFlowTypeAdminUserPasswordAuth),
	} {
		if err != nil {
			t.Error(err)
		}
	}

	assertAPIErrorCode(t, signIn(byDefault, types.AuthFlowTypeUserPasswordAuth), "InvalidParameterException")
	assertAPIErrorCode(t, signInAsAdmin(byDefault, types.AuthFlowTypeAdminUserPasswordAuth), "InvalidParameterException")
	// Each operation has its own password flow.
	assertAPIErrorCode(t, signIn(every, types.AuthFlowTypeAdminUserPasswordAuth), "InvalidParameterException")
	assertAPIErrorCode(t, signInAsAdmin(every, types.AuthFlowTypeUserPasswordAuth), "InvalidParameterException")
	assertAPIErrorCode(t, signIn(every, types.AuthFlowTypeCustomAuth), "InvalidParameterException")
}

func TestCognito_RefreshToken(t *testing.T) {
	client := newCognitoClient(t)
	ctx := t.Context()
	poolID := createCognitoPool(t, client, &cognitoidentityprovider.CreateUserPoolInput{})
	clientID := createCognitoClientID(t, client, poolID)
	otherClientID := createCognitoClientID(t, client, poolID)
	createCognitoUser(t, client, poolID, "alice")
	confirmCognitoUser(t, client, poolID, "alice")

	signIn, err := signInCognitoUser(ctx, client, clientID, "alice", cognitoPassword)
	if err != nil {
		t.Fatal(err)
	}

	first := signIn.AuthenticationResult
	token := aws.ToString(first.RefreshToken)
	refresh := func(clientID, token string) (*cognitoidentityprovider.InitiateAuthOutput, error) {
		return client.InitiateAuth(ctx, &cognitoidentityprovider.InitiateAuthInput{
			ClientId: aws.String(clientID), AuthFlow: types.AuthFlowTypeRefreshTokenAuth,
			AuthParameters: map[string]string{"REFRESH_TOKEN": token},
		})
	}

	// Amplify refreshes with InitiateAuth or GetTokensFromRefreshToken. Neither
	// gives a new refresh token, and the user signed in when they did.
	checkRefreshed := func(result *types.AuthenticationResultType) {
		t.Helper()

		claims, before := tokenClaims(t, result.AccessToken), tokenClaims(t, first.AccessToken)
		if result.IdToken == nil || result.RefreshToken != nil ||
			claims["sub"] != before["sub"] || claims["auth_time"] != before["auth_time"] {
			t.Errorf("refreshed tokens = %+v with claims %v, want those of %v and no refresh token", result, claims, before)
		}
	}

	again, err := refresh(clientID, token)
	if err != nil {
		t.Fatal(err)
	}

	checkRefreshed(again.AuthenticationResult)

	got, err := client.GetTokensFromRefreshToken(ctx, &cognitoidentityprovider.GetTokensFromRefreshTokenInput{
		ClientId: aws.String(clientID), RefreshToken: aws.String(token),
	})
	if err != nil {
		t.Fatal(err)
	}

	checkRefreshed(got.AuthenticationResult)

	for _, refused := range []struct{ clientID, token string }{
		{clientID, "unknown-token"},
		{otherClientID, token},
	} {
		_, err := refresh(refused.clientID, refused.token)
		assertAPIErrorCode(t, err, "NotAuthorizedException")
	}

	if _, err := client.AdminDeleteUser(ctx, &cognitoidentityprovider.AdminDeleteUserInput{
		UserPoolId: aws.String(poolID), Username: aws.String("alice"),
	}); err != nil {
		t.Fatal(err)
	}

	createCognitoUser(t, client, poolID, "alice")

	// The user of the same name is someone else.
	_, err = refresh(clientID, token)
	assertAPIErrorCode(t, err, "NotAuthorizedException")
}

func TestCognito_Passwords(t *testing.T) {
	client := newCognitoClient(t)
	ctx := t.Context()
	poolID := createCognitoPool(t, client, &cognitoidentityprovider.CreateUserPoolInput{})
	clientID := createCognitoClientID(t, client, poolID)

	// The administrator gives no temporary password, so nobody knows it.
	createCognitoUser(t, client, poolID, "invited")

	_, err := client.InitiateAuth(ctx, &cognitoidentityprovider.InitiateAuthInput{
		ClientId: aws.String(clientID), AuthFlow: types.AuthFlowTypeUserPasswordAuth,
		AuthParameters: map[string]string{"USERNAME": "invited"},
	})
	assertAPIErrorCode(t, err, "NotAuthorizedException")
}
