//go:build integration

package integration

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	"github.com/aws/aws-sdk-go-v2/service/cognitoidentityprovider"
	"github.com/aws/aws-sdk-go-v2/service/cognitoidentityprovider/types"
	"github.com/sivchari/golden"
)

// cognitoPassword is the password of the users that these tests create.
const cognitoPassword = "Passw0rd!"

// maxCognitoPages bounds a pagination loop, so that a token which never ends it
// fails the test instead of hanging it.
const maxCognitoPages = 200

// cognitoListFunc reads one page of a list.
type cognitoListFunc func(limit *int32, token *string) ([]string, *string, error)

func newCognitoClient(t *testing.T) *cognitoidentityprovider.Client {
	t.Helper()

	return cognitoidentityprovider.NewFromConfig(awsConfig(t), func(o *cognitoidentityprovider.Options) {
		o.BaseEndpoint = aws.String(testEndpoint())
	})
}

// createCognitoPool creates a pool that is deleted with the test and returns its
// ID.
func createCognitoPool(t *testing.T, client *cognitoidentityprovider.Client, input *cognitoidentityprovider.CreateUserPoolInput) string {
	t.Helper()

	if input.PoolName == nil {
		input.PoolName = aws.String("test-cognito-pool")
	}

	out, err := client.CreateUserPool(t.Context(), input)
	if err != nil {
		t.Fatal(err)
	}

	id := aws.ToString(out.UserPool.Id)

	t.Cleanup(func() {
		_, _ = client.DeleteUserPool(context.Background(), &cognitoidentityprovider.DeleteUserPoolInput{
			UserPoolId: aws.String(id),
		})
	})

	return id
}

// createCognitoClientID creates a client that takes every flow these tests use.
func createCognitoClientID(t *testing.T, client *cognitoidentityprovider.Client, poolID string) string {
	t.Helper()

	out, err := client.CreateUserPoolClient(t.Context(), &cognitoidentityprovider.CreateUserPoolClientInput{
		UserPoolId: aws.String(poolID), ClientName: aws.String("test-client"),
		ExplicitAuthFlows: []types.ExplicitAuthFlowsType{
			types.ExplicitAuthFlowsTypeAllowUserPasswordAuth, types.ExplicitAuthFlowsTypeAllowAdminUserPasswordAuth,
			types.ExplicitAuthFlowsTypeAllowUserSrpAuth, types.ExplicitAuthFlowsTypeAllowRefreshTokenAuth,
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	return aws.ToString(out.UserPoolClient.ClientId)
}

// createCognitoUser creates a user with the given attributes, as pairs of a name
// and a value.
func createCognitoUser(t *testing.T, client *cognitoidentityprovider.Client, poolID, username string, namesAndValues ...string) {
	t.Helper()

	if _, err := client.AdminCreateUser(t.Context(), &cognitoidentityprovider.AdminCreateUserInput{
		UserPoolId: aws.String(poolID), Username: aws.String(username), UserAttributes: userAttributes(namesAndValues...),
	}); err != nil {
		t.Fatal(err)
	}
}

// confirmCognitoUser gives a user the permanent password cognitoPassword.
func confirmCognitoUser(t *testing.T, client *cognitoidentityprovider.Client, poolID, username string) {
	t.Helper()

	if _, err := client.AdminSetUserPassword(t.Context(), &cognitoidentityprovider.AdminSetUserPasswordInput{
		UserPoolId: aws.String(poolID), Username: aws.String(username),
		Password: aws.String(cognitoPassword), Permanent: true,
	}); err != nil {
		t.Fatal(err)
	}
}

func signUpCognitoUser(ctx context.Context, client *cognitoidentityprovider.Client, clientID, username string, namesAndValues ...string) (*cognitoidentityprovider.SignUpOutput, error) {
	return client.SignUp(ctx, &cognitoidentityprovider.SignUpInput{
		ClientId: aws.String(clientID), Username: aws.String(username),
		Password: aws.String(cognitoPassword), UserAttributes: userAttributes(namesAndValues...),
	})
}

func signInCognitoUser(ctx context.Context, client *cognitoidentityprovider.Client, clientID, username, password string) (*cognitoidentityprovider.InitiateAuthOutput, error) {
	return client.InitiateAuth(ctx, &cognitoidentityprovider.InitiateAuthInput{
		ClientId: aws.String(clientID), AuthFlow: types.AuthFlowTypeUserPasswordAuth,
		AuthParameters: map[string]string{"USERNAME": username, "PASSWORD": password},
	})
}

func userAttributes(namesAndValues ...string) []types.AttributeType {
	var attributes []types.AttributeType
	for i := 0; i+1 < len(namesAndValues); i += 2 {
		attributes = append(attributes, types.AttributeType{
			Name: aws.String(namesAndValues[i]), Value: aws.String(namesAndValues[i+1]),
		})
	}

	return attributes
}

func attributeMap(attributes []types.AttributeType) map[string]string {
	values := map[string]string{}
	for _, attribute := range attributes {
		values[aws.ToString(attribute.Name)] = aws.ToString(attribute.Value)
	}

	return values
}

func TestCognito_UserPool(t *testing.T) {
	client := newCognitoClient(t)
	ctx := t.Context()
	// The dates have second precision.
	start := time.Now().Truncate(time.Second)

	poolGolden := golden.New(t, golden.WithIgnoreFields("Id", "Arn", "CreationDate", "LastModifiedDate", "ResultMetadata"))
	describe := func(id string) *cognitoidentityprovider.DescribeUserPoolOutput {
		t.Helper()

		out, err := client.DescribeUserPool(ctx, &cognitoidentityprovider.DescribeUserPoolInput{UserPoolId: aws.String(id)})
		if err != nil {
			t.Fatal(err)
		}

		pool := out.UserPool
		assertRecent(t, start, pool.CreationDate, pool.LastModifiedDate)

		arn := aws.ToString(pool.Arn)
		if !strings.HasPrefix(id, testRegion()+"_") ||
			!strings.HasPrefix(arn, "arn:aws:cognito-idp:"+testRegion()+":") || !strings.HasSuffix(arn, ":userpool/"+id) {
			t.Errorf("pool %s has ARN %s, want both of region %s", id, arn, testRegion())
		}

		return out
	}

	poolGolden.Assert(t.Name()+"_defaults", describe(createCognitoPool(t, client, &cognitoidentityprovider.CreateUserPoolInput{})))

	id := createCognitoPool(t, client, &cognitoidentityprovider.CreateUserPoolInput{
		PoolName: aws.String("test-configured-pool"),
		Policies: &types.UserPoolPolicyType{PasswordPolicy: &types.PasswordPolicyType{
			MinimumLength: aws.Int32(10), RequireUppercase: true, RequireNumbers: true, TemporaryPasswordValidityDays: 3,
		}},
		LambdaConfig: &types.LambdaConfigType{
			PreSignUp:          aws.String("arn:aws:lambda:us-east-1:000000000000:function:pre-sign-up"),
			PostConfirmation:   aws.String("arn:aws:lambda:us-east-1:000000000000:function:post-confirmation"),
			PreTokenGeneration: aws.String("arn:aws:lambda:us-east-1:000000000000:function:pre-token"),
		},
		AutoVerifiedAttributes: []types.VerifiedAttributeType{types.VerifiedAttributeTypeEmail},
		UsernameAttributes:     []types.UsernameAttributeType{types.UsernameAttributeTypeEmail},
		MfaConfiguration:       types.UserPoolMfaTypeOptional,
		EmailConfiguration: &types.EmailConfigurationType{
			SourceArn:           aws.String("arn:aws:ses:us-east-1:000000000000:identity/from@example.com"),
			ReplyToEmailAddress: aws.String("reply@example.com"),
			EmailSendingAccount: types.EmailSendingAccountTypeDeveloper,
		},
		AdminCreateUserConfig: &types.AdminCreateUserConfigType{AllowAdminCreateUserOnly: true},
	})
	poolGolden.Assert(t.Name()+"_created", describe(id))

	// Every setting changes, since Cognito resets one that an update leaves out.
	if _, err := client.UpdateUserPool(ctx, &cognitoidentityprovider.UpdateUserPoolInput{
		UserPoolId: aws.String(id),
		Policies: &types.UserPoolPolicyType{PasswordPolicy: &types.PasswordPolicyType{
			MinimumLength: aws.Int32(12), RequireLowercase: true, RequireSymbols: true, TemporaryPasswordValidityDays: 5,
		}},
		LambdaConfig: &types.LambdaConfigType{
			CustomMessage: aws.String("arn:aws:lambda:us-east-1:000000000000:function:custom-message"),
		},
		AutoVerifiedAttributes: []types.VerifiedAttributeType{types.VerifiedAttributeTypePhoneNumber},
		MfaConfiguration:       types.UserPoolMfaTypeOn,
		EmailConfiguration: &types.EmailConfigurationType{
			EmailSendingAccount: types.EmailSendingAccountTypeCognitoDefault,
		},
		AdminCreateUserConfig: &types.AdminCreateUserConfigType{},
	}); err != nil {
		t.Fatal(err)
	}

	poolGolden.Assert(t.Name()+"_updated", describe(id))

	// An update that only renames the pool resets all else but how users sign in.
	if _, err := client.UpdateUserPool(ctx, &cognitoidentityprovider.UpdateUserPoolInput{
		UserPoolId: aws.String(id), PoolName: aws.String("test-renamed-pool"),
	}); err != nil {
		t.Fatal(err)
	}

	poolGolden.Assert(t.Name()+"_reset", describe(id))

	clientID := createCognitoClientID(t, client, id)
	createCognitoUser(t, client, id, "deleted@example.com")

	if _, err := client.DeleteUserPool(ctx, &cognitoidentityprovider.DeleteUserPoolInput{UserPoolId: aws.String(id)}); err != nil {
		t.Fatal(err)
	}

	_, err := client.DescribeUserPool(ctx, &cognitoidentityprovider.DescribeUserPoolInput{UserPoolId: aws.String(id)})
	assertAPIErrorCode(t, err, "ResourceNotFoundException")

	_, err = client.DescribeUserPoolClient(ctx, &cognitoidentityprovider.DescribeUserPoolClientInput{
		UserPoolId: aws.String(id), ClientId: aws.String(clientID),
	})
	assertAPIErrorCode(t, err, "ResourceNotFoundException")

	_, err = client.AdminGetUser(ctx, &cognitoidentityprovider.AdminGetUserInput{
		UserPoolId: aws.String(id), Username: aws.String("deleted@example.com"),
	})
	assertAPIErrorCode(t, err, "ResourceNotFoundException")

	_, err = client.UpdateUserPool(ctx, &cognitoidentityprovider.UpdateUserPoolInput{UserPoolId: aws.String(id)})
	assertAPIErrorCode(t, err, "ResourceNotFoundException")

	_, err = client.DeleteUserPool(ctx, &cognitoidentityprovider.DeleteUserPoolInput{UserPoolId: aws.String(id)})
	assertAPIErrorCode(t, err, "ResourceNotFoundException")
}

func TestCognito_UserPoolClient(t *testing.T) {
	client := newCognitoClient(t)
	ctx := t.Context()
	poolID := createCognitoPool(t, client, &cognitoidentityprovider.CreateUserPoolInput{})
	otherPoolID := createCognitoPool(t, client, &cognitoidentityprovider.CreateUserPoolInput{})

	created, err := client.CreateUserPoolClient(ctx, &cognitoidentityprovider.CreateUserPoolClientInput{
		UserPoolId: aws.String(poolID), ClientName: aws.String("test-configured-client"), GenerateSecret: true,
		RefreshTokenValidity: 7, AccessTokenValidity: aws.Int32(30), IdTokenValidity: aws.Int32(45),
		TokenValidityUnits: &types.TokenValidityUnitsType{
			AccessToken: types.TimeUnitsTypeMinutes, IdToken: types.TimeUnitsTypeMinutes, RefreshToken: types.TimeUnitsTypeDays,
		},
		ExplicitAuthFlows: []types.ExplicitAuthFlowsType{
			types.ExplicitAuthFlowsTypeAllowUserPasswordAuth, types.ExplicitAuthFlowsTypeAllowRefreshTokenAuth,
		},
		SupportedIdentityProviders: []string{"COGNITO"},
		CallbackURLs:               []string{"https://example.com/callback"},
		LogoutURLs:                 []string{"https://example.com/logout"},
		AllowedOAuthFlows:          []types.OAuthFlowType{types.OAuthFlowTypeCode},
		AllowedOAuthScopes:         []string{"openid", "email"},

		AllowedOAuthFlowsUserPoolClient: true,
		DefaultRedirectURI:              aws.String("https://example.com/callback"),
		PreventUserExistenceErrors:      types.PreventUserExistenceErrorTypesEnabled,
		EnableTokenRevocation:           aws.Bool(false),
		AuthSessionValidity:             aws.Int32(10),
		ReadAttributes:                  []string{"email"},
		WriteAttributes:                 []string{"name"},
	})
	if err != nil {
		t.Fatal(err)
	}

	id := created.UserPoolClient.ClientId
	describe := func(poolID string, clientID *string) (*cognitoidentityprovider.DescribeUserPoolClientOutput, error) {
		return client.DescribeUserPoolClient(ctx, &cognitoidentityprovider.DescribeUserPoolClientInput{
			UserPoolId: aws.String(poolID), ClientId: clientID,
		})
	}

	out, err := describe(poolID, id)
	if err != nil {
		t.Fatal(err)
	}

	secret := aws.ToString(created.UserPoolClient.ClientSecret)
	if secret == "" || aws.ToString(out.UserPoolClient.ClientSecret) != secret {
		t.Errorf("client secret: created %q, described %q", secret, aws.ToString(out.UserPoolClient.ClientSecret))
	}

	golden.New(t, golden.WithIgnoreFields("ClientId", "UserPoolId", "ClientSecret", "CreationDate", "LastModifiedDate", "ResultMetadata")).
		Assert(t.Name(), out)

	plain, err := describe(poolID, aws.String(createCognitoClientID(t, client, poolID)))
	if err != nil {
		t.Fatal(err)
	}

	if plain.UserPoolClient.ClientSecret != nil || plain.UserPoolClient.RefreshTokenValidity != 30 {
		t.Errorf("client without settings has secret %q and a refresh token of %d days, want none and 30",
			aws.ToString(plain.UserPoolClient.ClientSecret), plain.UserPoolClient.RefreshTokenValidity)
	}

	_, err = describe(otherPoolID, id)
	assertAPIErrorCode(t, err, "ResourceNotFoundException")

	_, err = client.DeleteUserPoolClient(ctx, &cognitoidentityprovider.DeleteUserPoolClientInput{
		UserPoolId: aws.String(otherPoolID), ClientId: id,
	})
	assertAPIErrorCode(t, err, "ResourceNotFoundException")

	if _, err := client.DeleteUserPoolClient(ctx, &cognitoidentityprovider.DeleteUserPoolClientInput{
		UserPoolId: aws.String(poolID), ClientId: id,
	}); err != nil {
		t.Fatal(err)
	}

	_, err = describe(poolID, id)
	assertAPIErrorCode(t, err, "ResourceNotFoundException")

	_, err = client.CreateUserPoolClient(ctx, &cognitoidentityprovider.CreateUserPoolClientInput{
		UserPoolId: aws.String(testRegion() + "_missing"), ClientName: aws.String("test-client"),
	})
	assertAPIErrorCode(t, err, "ResourceNotFoundException")
}

func TestCognito_Users(t *testing.T) {
	client := newCognitoClient(t)
	ctx := t.Context()
	start := time.Now().Truncate(time.Second)
	poolID := createCognitoPool(t, client, &cognitoidentityprovider.CreateUserPoolInput{})
	username := aws.String("alice")
	input := &cognitoidentityprovider.AdminCreateUserInput{
		UserPoolId: aws.String(poolID), Username: username, TemporaryPassword: aws.String("TempPass123!"),
		UserAttributes: userAttributes("email", "alice@example.com", "name", "Alice"),
	}

	created, err := client.AdminCreateUser(ctx, input)
	if err != nil {
		t.Fatal(err)
	}

	get := func() *cognitoidentityprovider.AdminGetUserOutput {
		t.Helper()

		out, err := client.AdminGetUser(ctx, &cognitoidentityprovider.AdminGetUserInput{
			UserPoolId: aws.String(poolID), Username: username,
		})
		if err != nil {
			t.Fatal(err)
		}

		return out
	}
	list := func() types.UserType {
		t.Helper()

		out, err := client.ListUsers(ctx, &cognitoidentityprovider.ListUsersInput{UserPoolId: aws.String(poolID)})
		if err != nil {
			t.Fatal(err)
		}

		if len(out.Users) != 1 {
			t.Fatalf("ListUsers gave %d users, want 1", len(out.Users))
		}

		return out.Users[0]
	}

	got := get()
	assertRecent(t, start, got.UserCreateDate, got.UserLastModifiedDate, list().UserCreateDate)

	attributes := attributeMap(got.UserAttributes)
	sub := attributes["sub"]
	delete(attributes, "sub")

	golden.New(t).Assert(t.Name(), map[string]any{
		"username": aws.ToString(got.Username), "status": got.UserStatus, "enabled": got.Enabled,
		"attributes": attributes,
	})

	for reading, attributes := range map[string][]types.AttributeType{
		"AdminCreateUser": created.User.Attributes, "ListUsers": list().Attributes,
	} {
		if other := attributeMap(attributes); sub == "" || other["sub"] != sub || other["email"] != "alice@example.com" {
			t.Errorf("%s gave attributes %v, want those of AdminGetUser with sub %q", reading, other, sub)
		}
	}

	requested, err := client.ListUsers(ctx, &cognitoidentityprovider.ListUsersInput{
		UserPoolId: aws.String(poolID), AttributesToGet: []string{"email"},
	})
	if err != nil {
		t.Fatal(err)
	}

	if got := attributeMap(requested.Users[0].Attributes); !maps.Equal(got, map[string]string{"email": "alice@example.com"}) {
		t.Errorf("ListUsers asked for email gave %v", got)
	}

	_, err = client.AdminCreateUser(ctx, input)
	assertAPIErrorCode(t, err, "UsernameExistsException")

	setPassword := func(username, password string, permanent bool) error {
		_, err := client.AdminSetUserPassword(ctx, &cognitoidentityprovider.AdminSetUserPasswordInput{
			UserPoolId: aws.String(poolID), Username: aws.String(username),
			Password: aws.String(password), Permanent: permanent,
		})

		return err
	}

	if err := setPassword(*username, "OtherTemp123!", false); err != nil {
		t.Fatal(err)
	}

	if status := get().UserStatus; status != types.UserStatusTypeForceChangePassword {
		t.Errorf("status after a temporary password = %s, want FORCE_CHANGE_PASSWORD", status)
	}

	if err := setPassword(*username, cognitoPassword, true); err != nil {
		t.Fatal(err)
	}

	if status := list().UserStatus; status != types.UserStatusTypeConfirmed {
		t.Errorf("status after a permanent password = %s, want CONFIRMED", status)
	}

	assertAPIErrorCode(t, setPassword(*username, "", true), "InvalidParameterException")
	assertAPIErrorCode(t, setPassword("nobody", cognitoPassword, true), "UserNotFoundException")

	remove := func() error {
		_, err := client.AdminDeleteUser(ctx, &cognitoidentityprovider.AdminDeleteUserInput{
			UserPoolId: aws.String(poolID), Username: username,
		})

		return err
	}

	if err := remove(); err != nil {
		t.Fatal(err)
	}

	_, err = client.AdminGetUser(ctx, &cognitoidentityprovider.AdminGetUserInput{
		UserPoolId: aws.String(poolID), Username: username,
	})
	assertAPIErrorCode(t, err, "UserNotFoundException")
	assertAPIErrorCode(t, remove(), "UserNotFoundException")
}

func TestCognito_SignUp(t *testing.T) {
	client := newCognitoClient(t)
	ctx := t.Context()
	poolID := createCognitoPool(t, client, &cognitoidentityprovider.CreateUserPoolInput{})
	clientID := createCognitoClientID(t, client, poolID)

	signedUp, err := signUpCognitoUser(ctx, client, clientID, "bob", "email", "bob@example.com")
	if err != nil {
		t.Fatal(err)
	}

	get := func() *cognitoidentityprovider.AdminGetUserOutput {
		t.Helper()

		out, err := client.AdminGetUser(ctx, &cognitoidentityprovider.AdminGetUserInput{
			UserPoolId: aws.String(poolID), Username: aws.String("bob"),
		})
		if err != nil {
			t.Fatal(err)
		}

		return out
	}

	got := get()
	attributes := attributeMap(got.UserAttributes)

	if signedUp.UserConfirmed || got.UserStatus != types.UserStatusTypeUnconfirmed {
		t.Errorf("after SignUp, confirmed = %v and status = %s", signedUp.UserConfirmed, got.UserStatus)
	}

	if sub := aws.ToString(signedUp.UserSub); sub == "" || attributes["sub"] != sub || attributes["email"] != "bob@example.com" {
		t.Errorf("SignUp gave sub %q, and the user has attributes %v", sub, attributes)
	}

	// Amplify sends a user on to confirm when it sees this.
	_, err = signInCognitoUser(ctx, client, clientID, "bob", cognitoPassword)
	assertAPIErrorCode(t, err, "UserNotConfirmedException")

	confirm := func(code string) error {
		_, err := client.ConfirmSignUp(ctx, &cognitoidentityprovider.ConfirmSignUpInput{
			ClientId: aws.String(clientID), Username: aws.String("bob"), ConfirmationCode: aws.String(code),
		})

		return err
	}

	assertAPIErrorCode(t, confirm("000000"), "CodeMismatchException")

	if status := get().UserStatus; status != types.UserStatusTypeUnconfirmed {
		t.Errorf("status after a wrong code = %s, want UNCONFIRMED", status)
	}

	if err := confirm("123456"); err != nil {
		t.Fatal(err)
	}

	if status := get().UserStatus; status != types.UserStatusTypeConfirmed {
		t.Errorf("status after ConfirmSignUp = %s, want CONFIRMED", status)
	}

	// A user is confirmed once.
	assertAPIErrorCode(t, confirm("000000"), "NotAuthorizedException")

	_, err = signInCognitoUser(ctx, client, clientID, "bob", "Wrong-passw0rd")
	assertAPIErrorCode(t, err, "NotAuthorizedException")

	// Cognito answers every mistake of a client with 400.
	refused := func(err error, code string) {
		t.Helper()

		assertAPIErrorCode(t, err, code)

		var response *awshttp.ResponseError
		if !errors.As(err, &response) || response.HTTPStatusCode() != http.StatusBadRequest {
			t.Errorf("%s was not answered with status 400: %v", code, err)
		}
	}

	_, err = signInCognitoUser(ctx, client, clientID, "nobody", cognitoPassword)
	refused(err, "UserNotFoundException")

	_, err = signInCognitoUser(ctx, client, "unknown", "bob", cognitoPassword)
	refused(err, "ResourceNotFoundException")

	_, err = signUpCognitoUser(ctx, client, clientID, "bob")
	refused(err, "UsernameExistsException")

	_, err = signUpCognitoUser(ctx, client, "unknown", "carol")
	refused(err, "ResourceNotFoundException")

	// Cognito chooses every sub.
	_, err = signUpCognitoUser(ctx, client, clientID, "carol", "sub", "chosen")
	assertAPIErrorCode(t, err, "InvalidParameterException")

	_, err = client.AdminCreateUser(ctx, &cognitoidentityprovider.AdminCreateUserInput{
		UserPoolId: aws.String(poolID), Username: aws.String("dave"), UserAttributes: userAttributes("sub", "chosen"),
	})
	assertAPIErrorCode(t, err, "InvalidParameterException")
}

func TestCognito_MfaConfig(t *testing.T) {
	client := newCognitoClient(t)
	ctx := t.Context()
	poolID := createCognitoPool(t, client, &cognitoidentityprovider.CreateUserPoolInput{})

	configGolden := golden.New(t, golden.WithIgnoreFields("ResultMetadata"))
	get := func() *cognitoidentityprovider.GetUserPoolMfaConfigOutput {
		t.Helper()

		out, err := client.GetUserPoolMfaConfig(ctx, &cognitoidentityprovider.GetUserPoolMfaConfigInput{
			UserPoolId: aws.String(poolID),
		})
		if err != nil {
			t.Fatal(err)
		}

		return out
	}

	configGolden.Assert(t.Name()+"_default", get())

	set := &cognitoidentityprovider.SetUserPoolMfaConfigInput{
		UserPoolId: aws.String(poolID), MfaConfiguration: types.UserPoolMfaTypeOptional,
		SoftwareTokenMfaConfiguration: &types.SoftwareTokenMfaConfigType{Enabled: true},
		SmsMfaConfiguration: &types.SmsMfaConfigType{
			SmsAuthenticationMessage: aws.String("Your code is {####}"),
			SmsConfiguration: &types.SmsConfigurationType{
				SnsCallerArn: aws.String("arn:aws:iam::000000000000:role/sms"), ExternalId: aws.String("external"),
			},
		},
	}

	out, err := client.SetUserPoolMfaConfig(ctx, set)
	if err != nil {
		t.Fatal(err)
	}

	configGolden.Assert(t.Name()+"_set", out)
	configGolden.Assert(t.Name()+"_after_set", get())

	// The pool and its MFA configuration say the same, whichever was changed.
	described, err := client.DescribeUserPool(ctx, &cognitoidentityprovider.DescribeUserPoolInput{UserPoolId: aws.String(poolID)})
	if err != nil {
		t.Fatal(err)
	}

	if got := described.UserPool.MfaConfiguration; got != types.UserPoolMfaTypeOptional {
		t.Errorf("DescribeUserPool has MFA %s after SetUserPoolMfaConfig, want OPTIONAL", got)
	}

	if _, err := client.UpdateUserPool(ctx, &cognitoidentityprovider.UpdateUserPoolInput{
		UserPoolId: aws.String(poolID), MfaConfiguration: types.UserPoolMfaTypeOn,
	}); err != nil {
		t.Fatal(err)
	}

	if got := get().MfaConfiguration; got != types.UserPoolMfaTypeOn {
		t.Errorf("GetUserPoolMfaConfig has MFA %s after UpdateUserPool, want ON", got)
	}

	set.UserPoolId = aws.String(testRegion() + "_missing")
	_, err = client.SetUserPoolMfaConfig(ctx, set)
	assertAPIErrorCode(t, err, "ResourceNotFoundException")
}

// How a list pages is the same for all three and tested in the service; this
// checks that each of them is wired to it.
func TestCognito_Pagination(t *testing.T) {
	client := newCognitoClient(t)
	ctx := t.Context()
	poolID := createCognitoPool(t, client, &cognitoidentityprovider.CreateUserPoolInput{})
	otherPoolID := createCognitoPool(t, client, &cognitoidentityprovider.CreateUserPoolInput{})
	// A client of another pool, which the list of this one leaves out.
	createCognitoClientID(t, client, otherPoolID)

	usernames := []string{"c", "a", "d"}
	pools := make([]string, 0, len(usernames))
	clients := make([]string, 0, len(usernames))

	for _, username := range usernames {
		createCognitoUser(t, client, poolID, username)
		createCognitoUser(t, client, otherPoolID, username)
		clients = append(clients, createCognitoClientID(t, client, poolID))
		pools = append(pools, createCognitoPool(t, client, &cognitoidentityprovider.CreateUserPoolInput{}))
	}

	listPools := func(limit *int32, token *string) ([]string, *string, error) {
		out, err := client.ListUserPools(ctx, &cognitoidentityprovider.ListUserPoolsInput{MaxResults: limit, NextToken: token})
		if err != nil {
			return nil, nil, err
		}

		page := []string{}
		for _, pool := range out.UserPools {
			page = append(page, aws.ToString(pool.Id))
		}

		return page, out.NextToken, nil
	}
	listClients := func(poolID string) cognitoListFunc {
		return func(limit *int32, token *string) ([]string, *string, error) {
			out, err := client.ListUserPoolClients(ctx, &cognitoidentityprovider.ListUserPoolClientsInput{
				UserPoolId: aws.String(poolID), MaxResults: limit, NextToken: token,
			})
			if err != nil {
				return nil, nil, err
			}

			page := []string{}
			for _, userPoolClient := range out.UserPoolClients {
				page = append(page, aws.ToString(userPoolClient.ClientId))
			}

			return page, out.NextToken, nil
		}
	}
	listUsers := func(poolID string) cognitoListFunc {
		return func(limit *int32, token *string) ([]string, *string, error) {
			out, err := client.ListUsers(ctx, &cognitoidentityprovider.ListUsersInput{
				UserPoolId: aws.String(poolID), Limit: limit, PaginationToken: token,
			})
			if err != nil {
				return nil, nil, err
			}

			page := []string{}
			for _, user := range out.Users {
				page = append(page, aws.ToString(user.Username))
			}

			return page, out.PaginationToken, nil
		}
	}

	// Other tests leave pools behind.
	listed := readCognitoList(t, listPools)
	for _, id := range pools {
		if !slices.Contains(listed, id) {
			t.Errorf("ListUserPools left out %s", id)
		}
	}

	slices.Sort(clients)

	if got := readCognitoList(t, listClients(poolID)); !slices.Equal(got, clients) {
		t.Errorf("ListUserPoolClients gave %v, want %v", got, clients)
	}

	if got, want := readCognitoList(t, listUsers(poolID)), []string{"a", "c", "d"}; !slices.Equal(got, want) {
		t.Errorf("ListUsers gave %v, want %v", got, want)
	}

	// ListUsers documents 0 as a valid Limit.
	if all, _, err := listUsers(poolID)(aws.Int32(0), nil); err != nil || len(all) != len(usernames) {
		t.Errorf("ListUsers with Limit 0 gave %v, %v", all, err)
	}

	for _, list := range []cognitoListFunc{listPools, listClients(poolID), listUsers(poolID)} {
		_, _, err := list(aws.Int32(61), nil)
		assertAPIErrorCode(t, err, "InvalidParameterException")

		_, _, err = list(aws.Int32(1), aws.String("not-a-token"))
		assertAPIErrorCode(t, err, "InvalidParameterException")
	}

	for _, list := range []func(string) cognitoListFunc{listClients, listUsers} {
		_, token, err := list(poolID)(aws.Int32(1), nil)
		if err != nil {
			t.Fatal(err)
		}

		_, _, err = list(otherPoolID)(aws.Int32(1), token)
		assertAPIErrorCode(t, err, "InvalidParameterException")
	}
}

// readCognitoList reads a list one item at a time and returns its items in the
// order read.
func readCognitoList(t *testing.T, list cognitoListFunc) []string {
	t.Helper()

	var (
		items []string
		token *string
	)

	for range maxCognitoPages {
		page, next, err := list(aws.Int32(1), token)
		if err != nil {
			t.Fatal(err)
		}

		if len(page) > 1 {
			t.Fatalf("a page of one has %v", page)
		}

		items = append(items, page...)

		if token = next; token == nil {
			return items
		}
	}

	t.Fatalf("the list does not end: %v", items)

	return nil
}
