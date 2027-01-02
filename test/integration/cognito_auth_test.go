//go:build integration

package integration

import (
	"crypto/hmac"
	"crypto/sha256"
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

// An application reads who signed in from the ID token.
func TestCognito_IDTokenClaims(t *testing.T) {
	client := newCognitoClient(t)
	ctx := t.Context()
	poolID := createCognitoPool(t, client, &cognitoidentityprovider.CreateUserPoolInput{})
	clientID := createCognitoClientID(t, client, poolID)
	createCognitoUser(t, client, poolID, "alice",
		"name", "Alice", "custom:tenant", "acme", "phone_number", "+15555550100", "phone_number_verified", "false",
		"aud", "another-client")
	confirmCognitoUser(t, client, poolID, "alice")

	out, err := signInCognitoUser(ctx, client, clientID, "alice", cognitoPassword)
	if err != nil {
		t.Fatal(err)
	}

	claims := tokenClaims(t, out.AuthenticationResult.IdToken)
	for name, want := range map[string]any{
		"name": "Alice", "custom:tenant": "acme", "phone_number": "+15555550100", "phone_number_verified": false,
		// An attribute does not replace what the token says of itself.
		"aud": clientID,
		// The user has no email address, which is not an empty one.
		"email": nil,
	} {
		if got := claims[name]; got != want {
			t.Errorf("claim %s = %#v, want %#v", name, got, want)
		}
	}
}

// Every way of setting a password holds it to the policy of the pool.
func TestCognito_PasswordPolicy(t *testing.T) {
	client := newCognitoClient(t)
	ctx := t.Context()
	poolID := createCognitoPool(t, client, &cognitoidentityprovider.CreateUserPoolInput{
		Policies: &types.UserPoolPolicyType{PasswordPolicy: &types.PasswordPolicyType{
			MinimumLength: aws.Int32(10), RequireUppercase: true, RequireNumbers: true,
		}},
	})
	clientID := createCognitoClientID(t, client, poolID)

	create := func(username, temporary string) error {
		_, err := client.AdminCreateUser(ctx, &cognitoidentityprovider.AdminCreateUserInput{
			UserPoolId: aws.String(poolID), Username: aws.String(username), TemporaryPassword: aws.String(temporary),
		})

		return err
	}
	set := func(poolID, password string) error {
		_, err := client.AdminSetUserPassword(ctx, &cognitoidentityprovider.AdminSetUserPasswordInput{
			UserPoolId: aws.String(poolID), Username: aws.String("alice"), Password: aws.String(password), Permanent: true,
		})

		return err
	}

	_, err := client.SignUp(ctx, &cognitoidentityprovider.SignUpInput{
		ClientId: aws.String(clientID), Username: aws.String("bob"), Password: aws.String("Sh0rt"),
	})
	assertAPIErrorCode(t, err, "InvalidPasswordException")
	assertAPIErrorCode(t, create("alice", "n0-uppercase"), "InvalidPasswordException")

	// The pool asks for no symbol and no lower-case letter.
	if err := create("alice", "TEMPORARY01"); err != nil {
		t.Fatal(err)
	}

	assertAPIErrorCode(t, set(poolID, "NoNumbersHere"), "InvalidPasswordException")
	assertAPIErrorCode(t, set(poolID, " PADDED0000"), "InvalidPasswordException")

	challenge, err := signInCognitoUser(ctx, client, clientID, "alice", "TEMPORARY01")
	if err != nil {
		t.Fatal(err)
	}

	respond := func(password string) error {
		_, err := client.RespondToAuthChallenge(ctx, &cognitoidentityprovider.RespondToAuthChallengeInput{
			ClientId: aws.String(clientID), ChallengeName: challenge.ChallengeName, Session: challenge.Session,
			ChallengeResponses: map[string]string{"USERNAME": "alice", "NEW_PASSWORD": password},
		})

		return err
	}
	assertAPIErrorCode(t, respond("weak"), "InvalidPasswordException")

	if err := respond("CH0SENPASSWORD"); err != nil {
		t.Error(err)
	}

	// A pool given no policy asks for every kind of character.
	byDefault := createCognitoPool(t, client, &cognitoidentityprovider.CreateUserPoolInput{})
	createCognitoUser(t, client, byDefault, "alice")
	assertAPIErrorCode(t, set(byDefault, "Passw0rdNoSymbol"), "InvalidPasswordException")
}

// secretHash is what a request for a client with a secret sends to show that it
// knows it.
func secretHash(secret, username, clientID string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(username + clientID))

	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

func TestCognito_ClientSecret(t *testing.T) {
	client := newCognitoClient(t)
	ctx := t.Context()
	poolID := createCognitoPool(t, client, &cognitoidentityprovider.CreateUserPoolInput{})

	settings, err := client.CreateUserPoolClient(ctx, &cognitoidentityprovider.CreateUserPoolClientInput{
		UserPoolId: aws.String(poolID), ClientName: aws.String("secret-client"), GenerateSecret: true,
		ExplicitAuthFlows: []types.ExplicitAuthFlowsType{
			types.ExplicitAuthFlowsTypeAllowUserPasswordAuth, types.ExplicitAuthFlowsTypeAllowUserSrpAuth,
			types.ExplicitAuthFlowsTypeAllowRefreshTokenAuth,
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	clientID, secret := aws.ToString(settings.UserPoolClient.ClientId), aws.ToString(settings.UserPoolClient.ClientSecret)
	hash := secretHash(secret, "alice", clientID)
	wrong := secretHash("another-secret", "alice", clientID)

	signUp := func(hash *string) error {
		_, err := client.SignUp(ctx, &cognitoidentityprovider.SignUpInput{
			ClientId: aws.String(clientID), Username: aws.String("alice"), Password: aws.String(cognitoPassword),
			SecretHash: hash,
		})

		return err
	}
	assertAPIErrorCode(t, signUp(nil), "NotAuthorizedException")
	assertAPIErrorCode(t, signUp(&wrong), "NotAuthorizedException")

	if err := signUp(&hash); err != nil {
		t.Fatal(err)
	}

	confirm := func(hash *string) error {
		_, err := client.ConfirmSignUp(ctx, &cognitoidentityprovider.ConfirmSignUpInput{
			ClientId: aws.String(clientID), Username: aws.String("alice"), ConfirmationCode: aws.String("123456"),
			SecretHash: hash,
		})

		return err
	}
	assertAPIErrorCode(t, confirm(nil), "NotAuthorizedException")

	if err := confirm(&hash); err != nil {
		t.Fatal(err)
	}

	signIn := func(flow types.AuthFlowType, parameters map[string]string) (*cognitoidentityprovider.InitiateAuthOutput, error) {
		return client.InitiateAuth(ctx, &cognitoidentityprovider.InitiateAuthInput{
			ClientId: aws.String(clientID), AuthFlow: flow, AuthParameters: parameters,
		})
	}
	password := map[string]string{"USERNAME": "alice", "PASSWORD": cognitoPassword}

	_, err = signIn(types.AuthFlowTypeUserPasswordAuth, password)
	assertAPIErrorCode(t, err, "NotAuthorizedException")

	password["SECRET_HASH"] = hash

	signedIn, err := signIn(types.AuthFlowTypeUserPasswordAuth, password)
	if err != nil {
		t.Fatal(err)
	}

	refresh := map[string]string{"REFRESH_TOKEN": aws.ToString(signedIn.AuthenticationResult.RefreshToken)}

	_, err = signIn(types.AuthFlowTypeRefreshTokenAuth, refresh)
	assertAPIErrorCode(t, err, "NotAuthorizedException")

	// A refresh names no user, and clients hash the sub or the username.
	sub, _ := tokenClaims(t, signedIn.AuthenticationResult.AccessToken)["sub"].(string)
	refresh["SECRET_HASH"] = secretHash(secret, sub, clientID)

	if _, err := signIn(types.AuthFlowTypeRefreshTokenAuth, refresh); err != nil {
		t.Error(err)
	}

	session := newSRPSession(t)
	parameters := session.parameters("alice")
	parameters["SECRET_HASH"] = hash

	respond := func(hash string) error {
		challenge, err := signIn(types.AuthFlowTypeUserSrpAuth, parameters)
		if err != nil {
			t.Fatal(err)
		}

		responses := session.answer(t, poolID, cognitoPassword, challenge.ChallengeParameters)
		if hash != "" {
			responses["SECRET_HASH"] = hash
		}

		_, err = client.RespondToAuthChallenge(ctx, &cognitoidentityprovider.RespondToAuthChallengeInput{
			ClientId: aws.String(clientID), ChallengeName: challenge.ChallengeName, ChallengeResponses: responses,
		})

		return err
	}
	assertAPIErrorCode(t, respond(""), "NotAuthorizedException")

	if err := respond(hash); err != nil {
		t.Error(err)
	}
}

// A pool can keep sign-up to administrators, and an administrator's request must
// name the pool of the client.
func TestCognito_AdminOnly(t *testing.T) {
	client := newCognitoClient(t)
	ctx := t.Context()
	poolID := createCognitoPool(t, client, &cognitoidentityprovider.CreateUserPoolInput{
		AdminCreateUserConfig: &types.AdminCreateUserConfigType{AllowAdminCreateUserOnly: true},
	})
	clientID := createCognitoClientID(t, client, poolID)

	_, err := signUpCognitoUser(ctx, client, clientID, "mallory")
	assertAPIErrorCode(t, err, "NotAuthorizedException")

	createCognitoUser(t, client, poolID, "alice")
	confirmCognitoUser(t, client, poolID, "alice")

	_, err = client.AdminInitiateAuth(ctx, &cognitoidentityprovider.AdminInitiateAuthInput{
		UserPoolId: aws.String(createCognitoPool(t, client, &cognitoidentityprovider.CreateUserPoolInput{})),
		ClientId:   aws.String(clientID), AuthFlow: types.AuthFlowTypeAdminUserPasswordAuth,
		AuthParameters: map[string]string{"USERNAME": "alice", "PASSWORD": cognitoPassword},
	})
	assertAPIErrorCode(t, err, "ResourceNotFoundException")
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

func TestCognito_ResendInvitation(t *testing.T) {
	client := newCognitoClient(t)
	ctx := t.Context()
	poolID := createCognitoPool(t, client, &cognitoidentityprovider.CreateUserPoolInput{})
	clientID := createCognitoClientID(t, client, poolID)
	resend := func(username, password string) error {
		_, err := client.AdminCreateUser(ctx, &cognitoidentityprovider.AdminCreateUserInput{
			UserPoolId: aws.String(poolID), Username: aws.String(username),
			TemporaryPassword: aws.String(password), MessageAction: types.MessageActionTypeResend,
		})

		return err
	}

	createCognitoUser(t, client, poolID, "invited")

	if err := resend("invited", "Resent123!"); err != nil {
		t.Fatalf("inviting again: %v", err)
	}

	out, err := signInCognitoUser(ctx, client, clientID, "invited", "Resent123!")
	if err != nil || out.ChallengeName != types.ChallengeNameTypeNewPasswordRequired {
		t.Errorf("signing in with the password sent again = %+v, %v, want a new password challenge", out, err)
	}

	assertAPIErrorCode(t, resend("nobody", "Resent123!"), "UserNotFoundException")

	// A user who has chosen a password keeps it.
	confirmCognitoUser(t, client, poolID, "invited")
	assertAPIErrorCode(t, resend("invited", "Resent123!"), "UnsupportedUserStateException")
}

func TestCognito_Passwords(t *testing.T) {
	client := newCognitoClient(t)
	ctx := t.Context()
	poolID := createCognitoPool(t, client, &cognitoidentityprovider.CreateUserPoolInput{})
	clientID := createCognitoClientID(t, client, poolID)

	// The administrator gives no temporary password, so nobody knows it.
	createCognitoUser(t, client, poolID, "invited")

	// A request that lacks a parameter of its flow is told which one.
	for missing, parameters := range map[string]map[string]string{
		"PASSWORD": {"USERNAME": "invited"},
		"USERNAME": {"PASSWORD": cognitoPassword},
	} {
		_, err := client.InitiateAuth(ctx, &cognitoidentityprovider.InitiateAuthInput{
			ClientId: aws.String(clientID), AuthFlow: types.AuthFlowTypeUserPasswordAuth, AuthParameters: parameters,
		})
		assertAPIErrorCode(t, err, "InvalidParameterException")

		if want := "Missing required parameter " + missing; err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("without %s: %v, want %q", missing, err, want)
		}
	}

	_, err := signInCognitoUser(ctx, client, clientID, "invited", "Any password 1!")
	assertAPIErrorCode(t, err, "NotAuthorizedException")
}
