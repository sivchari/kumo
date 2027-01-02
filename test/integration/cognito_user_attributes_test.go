//go:build integration

package integration

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cognitoidentityprovider"
	"github.com/sivchari/golden"
)

// phoneNumberClaim returns the phone_number claim of an ID token.
func phoneNumberClaim(t *testing.T, idToken *string) any {
	t.Helper()

	parts := strings.Split(aws.ToString(idToken), ".")
	if len(parts) != 3 {
		t.Fatalf("ID token has %d parts", len(parts))
	}

	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		t.Fatal(err)
	}

	claims := map[string]any{}
	if err := json.Unmarshal(payload, &claims); err != nil {
		t.Fatal(err)
	}

	return claims["phone_number"]
}

func TestCognito_UserAttributes(t *testing.T) {
	client := newCognitoClient(t)
	ctx := t.Context()
	poolID := createCognitoPool(t, client, &cognitoidentityprovider.CreateUserPoolInput{})
	clientID := createCognitoClientID(t, client, poolID)
	username := aws.String("attributes-user")
	create := func() {
		createCognitoUser(t, client, poolID, *username, "email", "old@example.com", "email_verified", "true", "name", "Old")
		confirmCognitoUser(t, client, poolID, *username)
	}

	create()

	// got holds the attributes, but sub, that the user has after each step.
	got := map[string]map[string]string{}
	record := func(step string) {
		t.Helper()

		out, err := client.AdminGetUser(ctx, &cognitoidentityprovider.AdminGetUserInput{
			UserPoolId: aws.String(poolID), Username: username,
		})
		if err != nil {
			t.Fatal(err)
		}

		got[step] = attributeMap(out.UserAttributes)
		delete(got[step], "sub")
	}
	adminUpdate := func(namesAndValues ...string) error {
		_, err := client.AdminUpdateUserAttributes(ctx, &cognitoidentityprovider.AdminUpdateUserAttributesInput{
			UserPoolId: aws.String(poolID), Username: username, UserAttributes: userAttributes(namesAndValues...),
		})

		return err
	}
	signIn := func() (phoneNumber any, accessToken *string) {
		t.Helper()

		out, err := signInCognitoUser(ctx, client, clientID, *username, cognitoPassword)
		if err != nil {
			t.Fatal(err)
		}

		return phoneNumberClaim(t, out.AuthenticationResult.IdToken), out.AuthenticationResult.AccessToken
	}

	for _, change := range []struct {
		step    string
		changes []string
	}{
		{step: "1 the same address", changes: []string{"email", "old@example.com", "name", "Renamed"}},
		{step: "2 a new address", changes: []string{"email", "new@example.com", "phone_number", "+15550004444"}},
		{step: "3 a new address said to be verified", changes: []string{"email", "sure@example.com", "email_verified", "true"}},
	} {
		if err := adminUpdate(change.changes...); err != nil {
			t.Fatal(err)
		}

		record(change.step)
	}

	if _, err := client.AdminDeleteUserAttributes(ctx, &cognitoidentityprovider.AdminDeleteUserAttributesInput{
		UserPoolId: aws.String(poolID), Username: username, UserAttributeNames: []string{"name", "email"},
	}); err != nil {
		t.Fatal(err)
	}

	record("4 AdminDeleteUserAttributes")

	phoneNumber, accessToken := signIn()
	if phoneNumber != "+15550004444" {
		t.Errorf("phone_number claim = %v, want +15550004444", phoneNumber)
	}

	if _, err := client.UpdateUserAttributes(ctx, &cognitoidentityprovider.UpdateUserAttributesInput{
		AccessToken:    accessToken,
		UserAttributes: userAttributes("name", "Own", "email", "own@example.com", "email_verified", "true"),
	}); err != nil {
		t.Fatal(err)
	}

	record("5 UpdateUserAttributes")

	if _, err := client.DeleteUserAttributes(ctx, &cognitoidentityprovider.DeleteUserAttributesInput{
		AccessToken: accessToken, UserAttributeNames: []string{"phone_number"},
	}); err != nil {
		t.Fatal(err)
	}

	record("6 DeleteUserAttributes")
	golden.New(t).Assert(t.Name(), got)

	if phoneNumber, _ := signIn(); phoneNumber != nil {
		t.Errorf("phone_number claim without the attribute = %v, want none", phoneNumber)
	}

	assertAPIErrorCode(t, adminUpdate("sub", "chosen"), "InvalidParameterException")

	own := func(token *string) error {
		_, err := client.UpdateUserAttributes(ctx, &cognitoidentityprovider.UpdateUserAttributesInput{
			AccessToken: token, UserAttributes: userAttributes("name", "Other"),
		})

		return err
	}

	assertAPIErrorCode(t, own(aws.String("not-a-token")), "NotAuthorizedException")

	// A user created again under the name is not the one the token was issued to.
	if _, err := client.AdminDeleteUser(ctx, &cognitoidentityprovider.AdminDeleteUserInput{
		UserPoolId: aws.String(poolID), Username: username,
	}); err != nil {
		t.Fatal(err)
	}

	create()
	assertAPIErrorCode(t, own(accessToken), "UserNotFoundException")
}
