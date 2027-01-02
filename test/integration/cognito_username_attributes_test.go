//go:build integration

package integration

import (
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cognitoidentityprovider"
	"github.com/aws/aws-sdk-go-v2/service/cognitoidentityprovider/types"
	"github.com/sivchari/golden"
)

// usersWithAttributes returns the attributes, but sub, of the users that the
// filter selects.
func usersWithAttributes(t *testing.T, client *cognitoidentityprovider.Client, poolID, filter string) []map[string]string {
	t.Helper()

	out, err := client.ListUsers(t.Context(), &cognitoidentityprovider.ListUsersInput{
		UserPoolId: aws.String(poolID), Filter: aws.String(filter),
	})
	if err != nil {
		t.Fatalf("ListUsers with filter %s: %v", filter, err)
	}

	users := make([]map[string]string, 0, len(out.Users))

	for _, user := range out.Users {
		attributes := attributeMap(user.Attributes)
		delete(attributes, "sub")

		users = append(users, attributes)
	}

	return users
}

func TestCognito_UsernameAttributes(t *testing.T) {
	client := newCognitoClient(t)
	ctx := t.Context()
	newPool := func(attributes ...types.UsernameAttributeType) (poolID, clientID string) {
		poolID = createCognitoPool(t, client, &cognitoidentityprovider.CreateUserPoolInput{UsernameAttributes: attributes})

		return poolID, createCognitoClientID(t, client, poolID)
	}
	emailPool, emailClient := newPool(types.UsernameAttributeTypeEmail)
	phonePool, phoneClient := newPool(types.UsernameAttributeTypePhoneNumber)
	plainPool, plainClient := newPool()

	signUp := func(clientID, username string, namesAndValues ...string) (string, error) {
		out, err := signUpCognitoUser(ctx, client, clientID, username, namesAndValues...)
		if err != nil {
			return "", err
		}

		return aws.ToString(out.UserSub), nil
	}
	mustSignUp := func(clientID, username string, namesAndValues ...string) string {
		t.Helper()

		sub, err := signUp(clientID, username, namesAndValues...)
		if err != nil {
			t.Fatalf("SignUp %s: %v", username, err)
		}

		return sub
	}

	const first, renamed = "first@example.com", "renamed@example.com"

	// What the request says about another address does not stay with this one.
	sub := mustSignUp(emailClient, first, "email", "other@example.com", "email_verified", "true")

	mustSignUp(phoneClient, "+15550003333")
	mustSignUp(plainClient, "plain@example.com")

	golden.New(t).Assert(t.Name(), map[string][]map[string]string{
		"email pool":                 usersWithAttributes(t, client, emailPool, ""),
		"phone number pool filtered": usersWithAttributes(t, client, phonePool, `phone_number = "+15550003333"`),
		"pool without them":          usersWithAttributes(t, client, plainPool, ""),
	})

	// A user signed up under a form the pool does not take could never be found.
	for clientID, username := range map[string]string{emailClient: "+15550009999", phoneClient: "no-number@example.com"} {
		_, err := signUp(clientID, username)
		assertAPIErrorCode(t, err, "InvalidParameterException")
	}

	get := func(username string) (*cognitoidentityprovider.AdminGetUserOutput, string, error) {
		out, err := client.AdminGetUser(ctx, &cognitoidentityprovider.AdminGetUserInput{
			UserPoolId: aws.String(emailPool), Username: aws.String(username),
		})
		if err != nil {
			return nil, "", err
		}

		return out, attributeMap(out.UserAttributes)["sub"], nil
	}

	reported, _, err := get(first)
	if err != nil {
		t.Fatal(err)
	}

	update := func(username, email string) error {
		_, err := client.AdminUpdateUserAttributes(ctx, &cognitoidentityprovider.AdminUpdateUserAttributesInput{
			UserPoolId: aws.String(emailPool), Username: aws.String(username),
			UserAttributes: userAttributes("email", email),
		})

		return err
	}

	confirmCognitoUser(t, client, emailPool, first)

	// Cognito names such a user by their sub, not by the address they gave.
	signedIn, err := signInCognitoUser(ctx, client, emailClient, first, cognitoPassword)
	if err != nil {
		t.Fatal(err)
	}

	claims := tokenClaims(t, signedIn.AuthenticationResult.IdToken)
	if aws.ToString(reported.Username) != sub || claims["cognito:username"] != sub {
		t.Errorf("Username = %s and cognito:username = %v, want the sub %s",
			aws.ToString(reported.Username), claims["cognito:username"], sub)
	}

	// An administrator's user gets their address and the same kind of name.
	createCognitoUser(t, client, emailPool, "invited@example.com")

	invited, invitedSub, err := get("invited@example.com")
	if err != nil {
		t.Fatal(err)
	}

	if aws.ToString(invited.Username) != invitedSub || attributeMap(invited.UserAttributes)["email"] != "invited@example.com" {
		t.Errorf("AdminCreateUser named the user %s with address %q, want the sub %s and the address",
			aws.ToString(invited.Username), attributeMap(invited.UserAttributes)["email"], invitedSub)
	}

	_, err = client.AdminCreateUser(ctx, &cognitoidentityprovider.AdminCreateUserInput{
		UserPoolId: aws.String(emailPool), Username: aws.String("no-address"),
	})
	assertAPIErrorCode(t, err, "InvalidParameterException")

	if err := update(first, renamed); err != nil {
		t.Fatal(err)
	}

	// The new address, sub and the Username reported before all mean the user.
	for _, username := range []string{renamed, sub, aws.ToString(reported.Username)} {
		if _, got, err := get(username); got != sub {
			t.Errorf("AdminGetUser(%s) found %q, %v, want %q", username, got, err, sub)
		}
	}

	signsIn := func(username string) bool {
		_, err := signInCognitoUser(ctx, client, emailClient, username, cognitoPassword)

		return err == nil
	}

	if !signsIn(renamed) || !signsIn(sub) || signsIn(first) {
		t.Errorf("after the change, sign-in as new = %v, sub = %v, old = %v",
			signsIn(renamed), signsIn(sub), signsIn(first))
	}

	_, err = signUp(emailClient, renamed)
	assertAPIErrorCode(t, err, "UsernameExistsException")

	// An address answers to the user who took it last, or cannot be taken.
	if second, err := signUp(emailClient, first); err == nil {
		if _, got, err := get(first); got != second {
			t.Errorf("AdminGetUser(%s) found %q, %v, want the user who signed up with it", first, got, err)
		}
	}

	mustSignUp(emailClient, "second@example.com")

	assertAPIErrorCode(t, update("second@example.com", renamed), "AliasExistsException")

	if _, err := client.AdminCreateUser(ctx, &cognitoidentityprovider.AdminCreateUserInput{
		UserPoolId: aws.String(emailPool), Username: aws.String("third@example.com"),
		UserAttributes: userAttributes("email", renamed),
	}); err == nil {
		t.Error("AdminCreateUser took an address in use")
	}

	// A deleted address no longer signs in, and comes back when it is set again.
	if err := update(sub, ""); err != nil {
		t.Fatal(err)
	}

	if signsIn(renamed) || signsIn(first) {
		t.Errorf("after deleting the address, sign-in as it = %v, as the one before it = %v", signsIn(renamed), signsIn(first))
	}

	if err := update(sub, renamed); err != nil || !signsIn(renamed) {
		t.Errorf("after setting the address back: error = %v, signs in = %v", err, signsIn(renamed))
	}
}
