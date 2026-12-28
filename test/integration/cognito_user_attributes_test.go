//go:build integration

package integration

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cognitoidentityprovider"
	"github.com/aws/aws-sdk-go-v2/service/cognitoidentityprovider/types"
	"github.com/sivchari/golden"
)

func userAttributes(namesAndValues ...string) []types.AttributeType {
	var attributes []types.AttributeType
	for i := 0; i+1 < len(namesAndValues); i += 2 {
		attributes = append(attributes, types.AttributeType{
			Name: aws.String(namesAndValues[i]), Value: aws.String(namesAndValues[i+1]),
		})
	}

	return attributes
}

// idTokenPhoneNumber returns the phone_number claim of the ID token that the
// user gets on signing in, and the access token that comes with it.
func idTokenPhoneNumber(t *testing.T, client *cognitoidentityprovider.Client, clientID, username string) (phoneNumber any, accessToken string) {
	t.Helper()

	out, err := client.InitiateAuth(t.Context(), &cognitoidentityprovider.InitiateAuthInput{
		ClientId: aws.String(clientID), AuthFlow: types.AuthFlowTypeUserPasswordAuth,
		AuthParameters: map[string]string{"USERNAME": username, "PASSWORD": "Passw0rd!"},
	})
	if err != nil {
		t.Fatal(err)
	}

	parts := strings.Split(aws.ToString(out.AuthenticationResult.IdToken), ".")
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

	return claims["phone_number"], aws.ToString(out.AuthenticationResult.AccessToken)
}

func TestCognito_UserAttributes(t *testing.T) {
	client := newCognitoClient(t)
	poolID := createUsernameAttributePool(t, client)
	clientID := createPagingPoolClient(t, client, poolID, "test-user-attributes-client")
	username := aws.String("attributes-user")

	if _, err := client.AdminCreateUser(t.Context(), &cognitoidentityprovider.AdminCreateUserInput{
		UserPoolId: aws.String(poolID), Username: username,
		UserAttributes: userAttributes("email", "old@example.com", "email_verified", "true", "name", "Old"),
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := client.AdminSetUserPassword(t.Context(), &cognitoidentityprovider.AdminSetUserPasswordInput{
		UserPoolId: aws.String(poolID), Username: username, Password: aws.String("Passw0rd!"), Permanent: true,
	}); err != nil {
		t.Fatal(err)
	}

	got := map[string]map[string]string{}
	record := func(step string) {
		got[step] = usersWithAttributes(t, client, poolID, "")[*username]
	}

	if _, err := client.AdminUpdateUserAttributes(t.Context(), &cognitoidentityprovider.AdminUpdateUserAttributesInput{
		UserPoolId: aws.String(poolID), Username: username,
		UserAttributes: userAttributes("email", "new@example.com", "phone_number", "+15550004444"),
	}); err != nil {
		t.Fatal(err)
	}

	record("1 AdminUpdateUserAttributes")

	if _, err := client.AdminDeleteUserAttributes(t.Context(), &cognitoidentityprovider.AdminDeleteUserAttributesInput{
		UserPoolId: aws.String(poolID), Username: username, UserAttributeNames: []string{"name"},
	}); err != nil {
		t.Fatal(err)
	}

	record("2 AdminDeleteUserAttributes")

	phoneNumber, accessToken := idTokenPhoneNumber(t, client, clientID, *username)
	if phoneNumber != "+15550004444" {
		t.Errorf("phone_number claim = %v, want +15550004444", phoneNumber)
	}

	if _, err := client.UpdateUserAttributes(t.Context(), &cognitoidentityprovider.UpdateUserAttributesInput{
		AccessToken:    aws.String(accessToken),
		UserAttributes: userAttributes("name", "New", "email", "own@example.com", "email_verified", "true"),
	}); err != nil {
		t.Fatal(err)
	}

	record("3 UpdateUserAttributes")

	if _, err := client.DeleteUserAttributes(t.Context(), &cognitoidentityprovider.DeleteUserAttributesInput{
		AccessToken: aws.String(accessToken), UserAttributeNames: []string{"phone_number"},
	}); err != nil {
		t.Fatal(err)
	}

	record("4 DeleteUserAttributes")

	if phoneNumber, _ := idTokenPhoneNumber(t, client, clientID, *username); phoneNumber != nil {
		t.Errorf("phone_number claim without the attribute = %v, want none", phoneNumber)
	}

	var unauthorized *types.NotAuthorizedException

	_, err := client.UpdateUserAttributes(t.Context(), &cognitoidentityprovider.UpdateUserAttributesInput{
		AccessToken: aws.String("not-a-token"), UserAttributes: userAttributes("name", "Other"),
	})
	if !errors.As(err, &unauthorized) {
		t.Errorf("UpdateUserAttributes without a token: error = %v, want NotAuthorizedException", err)
	}

	golden.New(t).Assert(t.Name(), got)
}

func TestCognito_UserAttributes_TakenEmail(t *testing.T) {
	client := newCognitoClient(t)
	poolID := createUsernameAttributePool(t, client, types.UsernameAttributeTypeEmail)
	clientID := createPagingPoolClient(t, client, poolID, "test-taken-email-client")

	for _, username := range []string{"first@example.com", "second@example.com"} {
		if _, err := client.SignUp(t.Context(), &cognitoidentityprovider.SignUpInput{
			ClientId: aws.String(clientID), Username: aws.String(username), Password: aws.String("Passw0rd!"),
		}); err != nil {
			t.Fatal(err)
		}
	}

	var taken *types.AliasExistsException

	_, err := client.AdminUpdateUserAttributes(t.Context(), &cognitoidentityprovider.AdminUpdateUserAttributesInput{
		UserPoolId: aws.String(poolID), Username: aws.String("second@example.com"),
		UserAttributes: userAttributes("email", "first@example.com"),
	})
	if !errors.As(err, &taken) {
		t.Errorf("AdminUpdateUserAttributes with a taken email: error = %v, want AliasExistsException", err)
	}
}
