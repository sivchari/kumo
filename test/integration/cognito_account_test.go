//go:build integration

package integration

import (
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cognitoidentityprovider"
	"github.com/aws/aws-sdk-go-v2/service/cognitoidentityprovider/types"
	"github.com/sivchari/golden"
)

// cognitoCode is the code that kumo takes wherever Cognito would send one.
const cognitoCode = "123456"

// cognitoAttributes returns the attributes of a user by name.
func cognitoAttributes(t *testing.T, client *cognitoidentityprovider.Client, poolID, username string) map[string]string {
	t.Helper()

	out, err := client.AdminGetUser(t.Context(), &cognitoidentityprovider.AdminGetUserInput{
		UserPoolId: aws.String(poolID), Username: aws.String(username),
	})
	if err != nil {
		t.Fatal(err)
	}

	attributes := map[string]string{}
	for _, attribute := range out.UserAttributes {
		attributes[aws.ToString(attribute.Name)] = aws.ToString(attribute.Value)
	}

	return attributes
}

// signUpConfirmed signs a user up and confirms them with the code.
func signUpConfirmed(t *testing.T, client *cognitoidentityprovider.Client, clientID, username string, namesAndValues ...string) {
	t.Helper()

	if _, err := signUpCognitoUser(t.Context(), client, clientID, username, namesAndValues...); err != nil {
		t.Fatal(err)
	}

	if _, err := client.ConfirmSignUp(t.Context(), &cognitoidentityprovider.ConfirmSignUpInput{
		ClientId: aws.String(clientID), Username: aws.String(username), ConfirmationCode: aws.String(cognitoCode),
	}); err != nil {
		t.Fatal(err)
	}
}

// cognitoTokens signs a user in with their password and returns the tokens.
func cognitoTokens(t *testing.T, client *cognitoidentityprovider.Client, clientID, username, password string) *types.AuthenticationResultType {
	t.Helper()

	out, err := signInCognitoUser(t.Context(), client, clientID, username, password)
	if err != nil {
		t.Fatal(err)
	}

	return out.AuthenticationResult
}

// TestCognito_GetUser checks that users read their own record with their access
// token, and with no other.
func TestCognito_GetUser(t *testing.T) {
	t.Parallel()

	client := newCognitoClient(t)
	poolID := createCognitoPool(t, client, &cognitoidentityprovider.CreateUserPoolInput{})
	clientID := createCognitoClientID(t, client, poolID)

	createCognitoUser(t, client, poolID, "self", "email", "self@example.com")
	confirmCognitoUser(t, client, poolID, "self")
	tokens := cognitoTokens(t, client, clientID, "self", cognitoPassword)

	out, err := client.GetUser(t.Context(), &cognitoidentityprovider.GetUserInput{AccessToken: tokens.AccessToken})
	if err != nil {
		t.Fatal(err)
	}

	attributes := map[string]string{}
	for _, attribute := range out.UserAttributes {
		attributes[aws.ToString(attribute.Name)] = aws.ToString(attribute.Value)
	}

	if sub := tokenClaims(t, tokens.AccessToken)["sub"]; attributes["sub"] != sub {
		t.Errorf("sub = %q, want that of the token %v", attributes["sub"], sub)
	}

	delete(attributes, "sub")
	golden.New(t).Assert(t.Name(), map[string]any{"username": out.Username, "attributes": attributes})

	_, err = client.GetUser(t.Context(), &cognitoidentityprovider.GetUserInput{AccessToken: tokens.IdToken})
	assertAPIErrorCode(t, err, "NotAuthorizedException")
}

// TestCognito_DeleteUser checks that users delete themselves, and nobody else,
// with their access token.
func TestCognito_DeleteUser(t *testing.T) {
	t.Parallel()

	client := newCognitoClient(t)
	ctx := t.Context()
	poolID := createCognitoPool(t, client, &cognitoidentityprovider.CreateUserPoolInput{})
	clientID := createCognitoClientID(t, client, poolID)

	for _, username := range []string{"self", "other"} {
		createCognitoUser(t, client, poolID, username)
		confirmCognitoUser(t, client, poolID, username)
	}

	tokens := cognitoTokens(t, client, clientID, "self", cognitoPassword)

	if _, err := client.DeleteUser(ctx, &cognitoidentityprovider.DeleteUserInput{AccessToken: tokens.AccessToken}); err != nil {
		t.Fatal(err)
	}

	left, err := client.ListUsers(ctx, &cognitoidentityprovider.ListUsersInput{UserPoolId: aws.String(poolID)})
	if err != nil {
		t.Fatal(err)
	}

	var usernames []string
	for _, user := range left.Users {
		usernames = append(usernames, aws.ToString(user.Username))
	}

	golden.New(t).Assert(t.Name(), usernames)
}

// TestCognito_ChangePassword checks that users change their password by knowing
// the one they have, and sign in with the new one only.
func TestCognito_ChangePassword(t *testing.T) {
	t.Parallel()

	client := newCognitoClient(t)
	ctx := t.Context()
	poolID := createCognitoPool(t, client, &cognitoidentityprovider.CreateUserPoolInput{})
	clientID := createCognitoClientID(t, client, poolID)

	createCognitoUser(t, client, poolID, "self")
	confirmCognitoUser(t, client, poolID, "self")
	tokens := cognitoTokens(t, client, clientID, "self", cognitoPassword)

	change := func(previous, proposed string) error {
		_, err := client.ChangePassword(ctx, &cognitoidentityprovider.ChangePasswordInput{
			AccessToken: tokens.AccessToken, PreviousPassword: aws.String(previous), ProposedPassword: aws.String(proposed),
		})

		return err
	}

	assertAPIErrorCode(t, change("Wrong123!", "Changed123!"), "NotAuthorizedException")
	assertAPIErrorCode(t, change(cognitoPassword, "weak"), "InvalidPasswordException")

	if err := change(cognitoPassword, "Changed123!"); err != nil {
		t.Fatal(err)
	}

	_, err := signInCognitoUser(ctx, client, clientID, "self", cognitoPassword)
	assertAPIErrorCode(t, err, "NotAuthorizedException")
	cognitoTokens(t, client, clientID, "self", "Changed123!")
}

// TestCognito_ForgotPassword checks that a user with a verified address chooses
// a new password with the code sent there, once, and that a user without one
// cannot.
func TestCognito_ForgotPassword(t *testing.T) {
	t.Parallel()

	client := newCognitoClient(t)
	ctx := t.Context()
	poolID := createCognitoPool(t, client, &cognitoidentityprovider.CreateUserPoolInput{
		AutoVerifiedAttributes: []types.VerifiedAttributeType{types.VerifiedAttributeTypeEmail},
	})
	clientID := createCognitoClientID(t, client, poolID)

	signUpConfirmed(t, client, clientID, "forgetful", "email", "forgetful@example.com")

	forgot := func(username string) (*cognitoidentityprovider.ForgotPasswordOutput, error) {
		return client.ForgotPassword(ctx, &cognitoidentityprovider.ForgotPasswordInput{
			ClientId: aws.String(clientID), Username: aws.String(username),
		})
	}
	reset := func(code, password string) error {
		_, err := client.ConfirmForgotPassword(ctx, &cognitoidentityprovider.ConfirmForgotPasswordInput{
			ClientId: aws.String(clientID), Username: aws.String("forgetful"),
			ConfirmationCode: aws.String(code), Password: aws.String(password),
		})

		return err
	}

	assertAPIErrorCode(t, reset(cognitoCode, "Reset123!"), "ExpiredCodeException")

	out, err := forgot("forgetful")
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name(), out)

	assertAPIErrorCode(t, reset("000000", "Reset123!"), "CodeMismatchException")
	assertAPIErrorCode(t, reset(cognitoCode, "weak"), "InvalidPasswordException")

	if err := reset(cognitoCode, "Reset123!"); err != nil {
		t.Fatal(err)
	}

	_, err = signInCognitoUser(ctx, client, clientID, "forgetful", cognitoPassword)
	assertAPIErrorCode(t, err, "NotAuthorizedException")
	cognitoTokens(t, client, clientID, "forgetful", "Reset123!")
	assertAPIErrorCode(t, reset(cognitoCode, "Again123!"), "ExpiredCodeException")

	// An address that nobody has shown to be theirs gets no code.
	createCognitoUser(t, client, poolID, "unverified", "email", "unverified@example.com")
	confirmCognitoUser(t, client, poolID, "unverified")

	_, err = forgot("unverified")
	assertAPIErrorCode(t, err, "InvalidParameterException")

	// A temporary password is replaced by signing in with it.
	createCognitoUser(t, client, poolID, "invited", "email", "invited@example.com", "email_verified", "true")

	_, err = forgot("invited")
	assertAPIErrorCode(t, err, "NotAuthorizedException")
}

// TestCognito_AdminResetUserPassword checks that a user whose password an
// administrator reset signs in only after choosing one with the code, and that
// a user to whom no code can go keeps theirs.
func TestCognito_AdminResetUserPassword(t *testing.T) {
	t.Parallel()

	client := newCognitoClient(t)
	ctx := t.Context()
	poolID := createCognitoPool(t, client, &cognitoidentityprovider.CreateUserPoolInput{})
	clientID := createCognitoClientID(t, client, poolID)

	createCognitoUser(t, client, poolID, "reset", "email", "reset@example.com", "email_verified", "true")
	confirmCognitoUser(t, client, poolID, "reset")
	createCognitoUser(t, client, poolID, "unreachable", "email", "unreachable@example.com")
	confirmCognitoUser(t, client, poolID, "unreachable")

	reset := func(username string) error {
		_, err := client.AdminResetUserPassword(ctx, &cognitoidentityprovider.AdminResetUserPasswordInput{
			UserPoolId: aws.String(poolID), Username: aws.String(username),
		})

		return err
	}

	assertAPIErrorCode(t, reset("unreachable"), "InvalidParameterException")
	cognitoTokens(t, client, clientID, "unreachable", cognitoPassword)

	if err := reset("reset"); err != nil {
		t.Fatal(err)
	}

	_, err := signInCognitoUser(ctx, client, clientID, "reset", cognitoPassword)
	assertAPIErrorCode(t, err, "PasswordResetRequiredException")

	user, err := client.AdminGetUser(ctx, &cognitoidentityprovider.AdminGetUserInput{
		UserPoolId: aws.String(poolID), Username: aws.String("reset"),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name(), user.UserStatus)

	if _, err := client.ConfirmForgotPassword(ctx, &cognitoidentityprovider.ConfirmForgotPasswordInput{
		ClientId: aws.String(clientID), Username: aws.String("reset"),
		ConfirmationCode: aws.String(cognitoCode), Password: aws.String("Chosen123!"),
	}); err != nil {
		t.Fatal(err)
	}

	cognitoTokens(t, client, clientID, "reset", "Chosen123!")
}

// TestCognito_GlobalSignOut checks that signing out everywhere, by the user or
// by an administrator, ends every session of the user and no later one.
func TestCognito_GlobalSignOut(t *testing.T) {
	t.Parallel()

	client := newCognitoClient(t)
	ctx := t.Context()
	poolID := createCognitoPool(t, client, &cognitoidentityprovider.CreateUserPoolInput{})
	clientID := createCognitoClientID(t, client, poolID)

	createCognitoUser(t, client, poolID, "self")
	confirmCognitoUser(t, client, poolID, "self")

	assertSignedOut := func(tokens *types.AuthenticationResultType) {
		t.Helper()

		_, err := client.GetUser(ctx, &cognitoidentityprovider.GetUserInput{AccessToken: tokens.AccessToken})
		assertAPIErrorCode(t, err, "NotAuthorizedException")

		_, err = client.InitiateAuth(ctx, &cognitoidentityprovider.InitiateAuthInput{
			ClientId: aws.String(clientID), AuthFlow: types.AuthFlowTypeRefreshTokenAuth,
			AuthParameters: map[string]string{"REFRESH_TOKEN": aws.ToString(tokens.RefreshToken)},
		})
		assertAPIErrorCode(t, err, "NotAuthorizedException")
	}

	first := cognitoTokens(t, client, clientID, "self", cognitoPassword)
	second := cognitoTokens(t, client, clientID, "self", cognitoPassword)

	if _, err := client.GlobalSignOut(ctx, &cognitoidentityprovider.GlobalSignOutInput{
		AccessToken: first.AccessToken,
	}); err != nil {
		t.Fatal(err)
	}

	assertSignedOut(first)
	assertSignedOut(second)

	third := cognitoTokens(t, client, clientID, "self", cognitoPassword)
	if _, err := client.GetUser(ctx, &cognitoidentityprovider.GetUserInput{AccessToken: third.AccessToken}); err != nil {
		t.Errorf("signing in again: %v", err)
	}

	if _, err := client.AdminUserGlobalSignOut(ctx, &cognitoidentityprovider.AdminUserGlobalSignOutInput{
		UserPoolId: aws.String(poolID), Username: aws.String("self"),
	}); err != nil {
		t.Fatal(err)
	}

	assertSignedOut(third)
}

// TestCognito_RevokeToken checks that revoking a refresh token ends its sign-in
// and no other.
func TestCognito_RevokeToken(t *testing.T) {
	t.Parallel()

	client := newCognitoClient(t)
	ctx := t.Context()
	poolID := createCognitoPool(t, client, &cognitoidentityprovider.CreateUserPoolInput{})
	clientID := createCognitoClientID(t, client, poolID)

	createCognitoUser(t, client, poolID, "self")
	confirmCognitoUser(t, client, poolID, "self")

	revoked := cognitoTokens(t, client, clientID, "self", cognitoPassword)
	kept := cognitoTokens(t, client, clientID, "self", cognitoPassword)

	revoke := func(token *string) error {
		_, err := client.RevokeToken(ctx, &cognitoidentityprovider.RevokeTokenInput{ClientId: aws.String(clientID), Token: token})

		return err
	}
	getUser := func(token *string) error {
		_, err := client.GetUser(ctx, &cognitoidentityprovider.GetUserInput{AccessToken: token})

		return err
	}

	assertAPIErrorCode(t, revoke(revoked.AccessToken), "UnsupportedTokenTypeException")

	if err := revoke(revoked.RefreshToken); err != nil {
		t.Fatal(err)
	}

	assertAPIErrorCode(t, getUser(revoked.AccessToken), "NotAuthorizedException")

	_, err := client.InitiateAuth(ctx, &cognitoidentityprovider.InitiateAuthInput{
		ClientId: aws.String(clientID), AuthFlow: types.AuthFlowTypeRefreshTokenAuth,
		AuthParameters: map[string]string{"REFRESH_TOKEN": aws.ToString(revoked.RefreshToken)},
	})
	assertAPIErrorCode(t, err, "NotAuthorizedException")

	if err := getUser(kept.AccessToken); err != nil {
		t.Errorf("the other sign-in: %v", err)
	}
}

// TestCognito_AdminConfirmSignUp checks that an administrator confirms a user
// who signed up, who can then sign in.
func TestCognito_AdminConfirmSignUp(t *testing.T) {
	t.Parallel()

	client := newCognitoClient(t)
	ctx := t.Context()
	poolID := createCognitoPool(t, client, &cognitoidentityprovider.CreateUserPoolInput{})
	clientID := createCognitoClientID(t, client, poolID)

	if _, err := signUpCognitoUser(ctx, client, clientID, "signedup"); err != nil {
		t.Fatal(err)
	}

	confirm := func() error {
		_, err := client.AdminConfirmSignUp(ctx, &cognitoidentityprovider.AdminConfirmSignUpInput{
			UserPoolId: aws.String(poolID), Username: aws.String("signedup"),
		})

		return err
	}

	if err := confirm(); err != nil {
		t.Fatal(err)
	}

	cognitoTokens(t, client, clientID, "signedup", cognitoPassword)
	assertAPIErrorCode(t, confirm(), "NotAuthorizedException")
}

// TestCognito_DisableUser checks that a disabled user cannot sign in, keeps no
// session, and signs in again once enabled.
func TestCognito_DisableUser(t *testing.T) {
	t.Parallel()

	client := newCognitoClient(t)
	ctx := t.Context()
	poolID := createCognitoPool(t, client, &cognitoidentityprovider.CreateUserPoolInput{})
	clientID := createCognitoClientID(t, client, poolID)

	createCognitoUser(t, client, poolID, "self")
	confirmCognitoUser(t, client, poolID, "self")
	tokens := cognitoTokens(t, client, clientID, "self", cognitoPassword)

	if _, err := client.AdminDisableUser(ctx, &cognitoidentityprovider.AdminDisableUserInput{
		UserPoolId: aws.String(poolID), Username: aws.String("self"),
	}); err != nil {
		t.Fatal(err)
	}

	_, err := signInCognitoUser(ctx, client, clientID, "self", cognitoPassword)
	assertAPIErrorCode(t, err, "NotAuthorizedException")

	_, err = client.GetUser(ctx, &cognitoidentityprovider.GetUserInput{AccessToken: tokens.AccessToken})
	assertAPIErrorCode(t, err, "NotAuthorizedException")

	out, err := client.AdminGetUser(ctx, &cognitoidentityprovider.AdminGetUserInput{
		UserPoolId: aws.String(poolID), Username: aws.String("self"),
	})
	if err != nil || out.Enabled {
		t.Fatalf("AdminGetUser = %+v, %v, want a disabled user", out, err)
	}

	if _, err := client.AdminEnableUser(ctx, &cognitoidentityprovider.AdminEnableUserInput{
		UserPoolId: aws.String(poolID), Username: aws.String("self"),
	}); err != nil {
		t.Fatal(err)
	}

	cognitoTokens(t, client, clientID, "self", cognitoPassword)
}

// TestCognito_ResendConfirmationCode checks that the code of a sign-up is sent
// again to the phone number of a user who has yet to confirm it.
func TestCognito_ResendConfirmationCode(t *testing.T) {
	t.Parallel()

	client := newCognitoClient(t)
	ctx := t.Context()
	poolID := createCognitoPool(t, client, &cognitoidentityprovider.CreateUserPoolInput{
		AutoVerifiedAttributes: []types.VerifiedAttributeType{types.VerifiedAttributeTypePhoneNumber},
	})
	clientID := createCognitoClientID(t, client, poolID)

	if _, err := signUpCognitoUser(ctx, client, clientID, "slow", "phone_number", "+15555550100"); err != nil {
		t.Fatal(err)
	}

	resend := func() (*cognitoidentityprovider.ResendConfirmationCodeOutput, error) {
		return client.ResendConfirmationCode(ctx, &cognitoidentityprovider.ResendConfirmationCodeInput{
			ClientId: aws.String(clientID), Username: aws.String("slow"),
		})
	}

	out, err := resend()
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name(), out)

	if _, err := client.ConfirmSignUp(ctx, &cognitoidentityprovider.ConfirmSignUpInput{
		ClientId: aws.String(clientID), Username: aws.String("slow"), ConfirmationCode: aws.String(cognitoCode),
	}); err != nil {
		t.Fatal(err)
	}

	_, err = resend()
	assertAPIErrorCode(t, err, "InvalidParameterException")
}

// TestCognito_DisableUser_HalfwayThroughNewPassword checks that a user disabled
// between asking for a new password and giving it does not get one.
func TestCognito_DisableUser_HalfwayThroughNewPassword(t *testing.T) {
	t.Parallel()

	client := newCognitoClient(t)
	ctx := t.Context()
	poolID := createCognitoPool(t, client, &cognitoidentityprovider.CreateUserPoolInput{
		AutoVerifiedAttributes: []types.VerifiedAttributeType{types.VerifiedAttributeTypeEmail},
	})
	clientID := createCognitoClientID(t, client, poolID)
	setEnabled := func(username string, enabled bool) {
		t.Helper()

		var err error
		if enabled {
			_, err = client.AdminEnableUser(ctx, &cognitoidentityprovider.AdminEnableUserInput{
				UserPoolId: aws.String(poolID), Username: aws.String(username),
			})
		} else {
			_, err = client.AdminDisableUser(ctx, &cognitoidentityprovider.AdminDisableUserInput{
				UserPoolId: aws.String(poolID), Username: aws.String(username),
			})
		}

		if err != nil {
			t.Fatal(err)
		}
	}

	// A reset that was asked for before.
	signUpConfirmed(t, client, clientID, "forgetful", "email", "forgetful@example.com")

	if _, err := client.ForgotPassword(ctx, &cognitoidentityprovider.ForgotPasswordInput{
		ClientId: aws.String(clientID), Username: aws.String("forgetful"),
	}); err != nil {
		t.Fatal(err)
	}

	setEnabled("forgetful", false)

	_, err := client.ConfirmForgotPassword(ctx, &cognitoidentityprovider.ConfirmForgotPasswordInput{
		ClientId: aws.String(clientID), Username: aws.String("forgetful"),
		ConfirmationCode: aws.String(cognitoCode), Password: aws.String("Reset123!"),
	})
	assertAPIErrorCode(t, err, "NotAuthorizedException")

	setEnabled("forgetful", true)
	cognitoTokens(t, client, clientID, "forgetful", cognitoPassword)

	// A challenge for a new password that was given before.
	if _, err := client.AdminCreateUser(ctx, &cognitoidentityprovider.AdminCreateUserInput{
		UserPoolId: aws.String(poolID), Username: aws.String("invited"), TemporaryPassword: aws.String("Temporary123!"),
	}); err != nil {
		t.Fatal(err)
	}

	challenge, err := signInCognitoUser(ctx, client, clientID, "invited", "Temporary123!")
	if err != nil {
		t.Fatal(err)
	}

	setEnabled("invited", false)

	_, err = client.RespondToAuthChallenge(ctx, &cognitoidentityprovider.RespondToAuthChallengeInput{
		ClientId: aws.String(clientID), ChallengeName: types.ChallengeNameTypeNewPasswordRequired, Session: challenge.Session,
		ChallengeResponses: map[string]string{"USERNAME": "invited", "NEW_PASSWORD": "Chosen123!"},
	})
	assertAPIErrorCode(t, err, "NotAuthorizedException")

	setEnabled("invited", true)

	again, err := signInCognitoUser(ctx, client, clientID, "invited", "Temporary123!")
	if err != nil || again.ChallengeName != types.ChallengeNameTypeNewPasswordRequired {
		t.Errorf("temporary password after enabling = %+v, %v, want the challenge again", again, err)
	}
}

// TestCognito_UpdateUserPoolClient checks that an update keeps the ID, secret
// and name of a client and resets the settings that it leaves out.
func TestCognito_UpdateUserPoolClient(t *testing.T) {
	t.Parallel()

	client := newCognitoClient(t)
	ctx := t.Context()
	poolID := createCognitoPool(t, client, &cognitoidentityprovider.CreateUserPoolInput{})

	created, err := client.CreateUserPoolClient(ctx, &cognitoidentityprovider.CreateUserPoolClientInput{
		UserPoolId: aws.String(poolID), ClientName: aws.String("web"), GenerateSecret: true,
		ExplicitAuthFlows: []types.ExplicitAuthFlowsType{types.ExplicitAuthFlowsTypeAllowUserPasswordAuth},
		LogoutURLs:        []string{"https://example.com/out"},
	})
	if err != nil {
		t.Fatal(err)
	}

	updated, err := client.UpdateUserPoolClient(ctx, &cognitoidentityprovider.UpdateUserPoolClientInput{
		UserPoolId: aws.String(poolID), ClientId: created.UserPoolClient.ClientId,
		CallbackURLs: []string{"https://example.com/in"},
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields(
		"ClientId", "UserPoolId", "ClientSecret", "CreationDate", "LastModifiedDate", "ResultMetadata",
	)).Assert(t.Name(), updated)

	got := updated.UserPoolClient
	if aws.ToString(got.ClientId) != aws.ToString(created.UserPoolClient.ClientId) ||
		aws.ToString(got.ClientSecret) != aws.ToString(created.UserPoolClient.ClientSecret) {
		t.Errorf("client = %s with secret %s, want the one created", aws.ToString(got.ClientId), aws.ToString(got.ClientSecret))
	}

	_, err = client.UpdateUserPoolClient(ctx, &cognitoidentityprovider.UpdateUserPoolClientInput{
		UserPoolId: aws.String(poolID), ClientId: aws.String("nobody"),
	})
	assertAPIErrorCode(t, err, "ResourceNotFoundException")
}

// TestCognito_ConfirmSignUpVerifies checks that confirming a sign-up verifies
// the one contact that the code went to, the phone number before the email
// address.
func TestCognito_ConfirmSignUpVerifies(t *testing.T) {
	t.Parallel()

	client := newCognitoClient(t)
	poolID := createCognitoPool(t, client, &cognitoidentityprovider.CreateUserPoolInput{
		AutoVerifiedAttributes: []types.VerifiedAttributeType{
			types.VerifiedAttributeTypeEmail, types.VerifiedAttributeTypePhoneNumber,
		},
	})
	clientID := createCognitoClientID(t, client, poolID)

	signUpConfirmed(t, client, clientID, "both", "email", "both@example.com", "phone_number", "+15555550100")

	got := cognitoAttributes(t, client, poolID, "both")
	if got["phone_number_verified"] != "true" || got["email_verified"] == "true" {
		t.Errorf("attributes = %v, want only the phone number verified", got)
	}

	signUpConfirmed(t, client, clientID, "mailonly", "email", "only@example.com")

	if got := cognitoAttributes(t, client, poolID, "mailonly"); got["email_verified"] != "true" {
		t.Errorf("attributes = %v, want the email address verified", got)
	}
}
