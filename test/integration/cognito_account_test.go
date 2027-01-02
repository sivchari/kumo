//go:build integration

package integration

import (
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cognitoidentityprovider"
	"github.com/aws/aws-sdk-go-v2/service/cognitoidentityprovider/types"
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
