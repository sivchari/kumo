//go:build integration

package integration

import (
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cognitoidentityprovider"
	"github.com/aws/aws-sdk-go-v2/service/cognitoidentityprovider/types"
	"github.com/sivchari/golden"
)

// TestCognito_AliasAttributes checks that users sign in with an address that
// they have verified or a preferred username, each of which only one user has,
// and that the last to verify an address has it.
func TestCognito_AliasAttributes(t *testing.T) {
	t.Parallel()

	client := newCognitoClient(t)
	ctx := t.Context()
	poolID := createCognitoPool(t, client, &cognitoidentityprovider.CreateUserPoolInput{
		AliasAttributes: []types.AliasAttributeType{
			types.AliasAttributeTypeEmail, types.AliasAttributeTypePreferredUsername,
		},
		AutoVerifiedAttributes: []types.VerifiedAttributeType{types.VerifiedAttributeTypeEmail},
	})
	clientID := createCognitoClientID(t, client, poolID)

	const address = "shared@example.com"

	signUp := func(username string) {
		t.Helper()

		if _, err := signUpCognitoUser(ctx, client, clientID, username, "email", address); err != nil {
			t.Fatal(err)
		}
	}
	confirm := func(username string, force bool) error {
		_, err := client.ConfirmSignUp(ctx, &cognitoidentityprovider.ConfirmSignUpInput{
			ClientId: aws.String(clientID), Username: aws.String(username),
			ConfirmationCode: aws.String(cognitoCode), ForceAliasCreation: force,
		})

		return err
	}
	// signedIn returns who the password signs in as name.
	signedIn := func(name string) any {
		t.Helper()

		return tokenClaims(t, cognitoTokens(t, client, clientID, name, cognitoPassword).AccessToken)["username"]
	}

	signUp("alice")

	_, err := signInCognitoUser(ctx, client, clientID, address, cognitoPassword)
	assertAPIErrorCode(t, err, "UserNotFoundException")

	if err := confirm("alice", false); err != nil {
		t.Fatal(err)
	}

	first := signedIn(address)

	// Another user can sign up with the address, but not have it as well.
	signUp("bob")
	assertAPIErrorCode(t, confirm("bob", false), "AliasExistsException")

	if err := confirm("bob", true); err != nil {
		t.Fatal(err)
	}

	second := signedIn(address)

	// Alice has it again once she shows that it reaches her.
	token := cognitoTokens(t, client, clientID, "alice", cognitoPassword).AccessToken

	if _, err := client.GetUserAttributeVerificationCode(ctx, &cognitoidentityprovider.GetUserAttributeVerificationCodeInput{
		AccessToken: token, AttributeName: aws.String("email"),
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := client.VerifyUserAttribute(ctx, &cognitoidentityprovider.VerifyUserAttributeInput{
		AccessToken: token, AttributeName: aws.String("email"), Code: aws.String(cognitoCode),
	}); err != nil {
		t.Fatal(err)
	}

	third := signedIn(address)

	prefer := func(username string) error {
		_, err := client.AdminUpdateUserAttributes(ctx, &cognitoidentityprovider.AdminUpdateUserAttributesInput{
			UserPoolId: aws.String(poolID), Username: aws.String(username),
			UserAttributes: userAttributes("preferred_username", "al"),
		})

		return err
	}

	if err := prefer("alice"); err != nil {
		t.Fatal(err)
	}

	assertAPIErrorCode(t, prefer("bob"), "AliasExistsException")
	golden.New(t).Assert(t.Name(), []any{first, second, third, signedIn("al")})

	_, err = client.AdminCreateUser(ctx, &cognitoidentityprovider.AdminCreateUserInput{
		UserPoolId: aws.String(poolID), Username: aws.String("carol"),
		UserAttributes: userAttributes("email", address, "email_verified", "true"),
	})
	assertAPIErrorCode(t, err, "AliasExistsException")

	_, err = signUpCognitoUser(ctx, client, clientID, "someone@example.com")
	assertAPIErrorCode(t, err, "InvalidParameterException")
}
