//go:build integration

package integration

import (
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cognitoidentityprovider"
	"github.com/aws/aws-sdk-go-v2/service/cognitoidentityprovider/types"
	"github.com/sivchari/golden"
)

// TestCognito_SignUpCodeDelivery checks that SignUp says where the code went in
// a pool that sends one, by which applications decide to ask for it.
func TestCognito_SignUpCodeDelivery(t *testing.T) {
	t.Parallel()

	client := newCognitoClient(t)
	delivery := func(input *cognitoidentityprovider.CreateUserPoolInput) *types.CodeDeliveryDetailsType {
		t.Helper()

		clientID := createCognitoClientID(t, client, createCognitoPool(t, client, input))

		out, err := signUpCognitoUser(t.Context(), client, clientID, "new", "phone_number", "+12065550100")
		if err != nil {
			t.Fatal(err)
		}

		return out.CodeDeliveryDetails
	}

	golden.New(t).Assert(t.Name(), []*types.CodeDeliveryDetailsType{
		delivery(&cognitoidentityprovider.CreateUserPoolInput{
			AutoVerifiedAttributes: []types.VerifiedAttributeType{types.VerifiedAttributeTypePhoneNumber},
		}),
		delivery(&cognitoidentityprovider.CreateUserPoolInput{}),
	})
}

// TestCognito_VerifyUserAttribute checks that users verify their address with
// the code that they ask for, or that is sent when they change it, and that no
// code verifies a value other than the one it was sent to.
func TestCognito_VerifyUserAttribute(t *testing.T) {
	t.Parallel()

	client := newCognitoClient(t)
	ctx := t.Context()
	poolID := createCognitoPool(t, client, &cognitoidentityprovider.CreateUserPoolInput{
		AutoVerifiedAttributes: []types.VerifiedAttributeType{types.VerifiedAttributeTypeEmail},
	})
	clientID := createCognitoClientID(t, client, poolID)

	createCognitoUser(t, client, poolID, "self", "email", "first@example.com")
	confirmCognitoUser(t, client, poolID, "self")
	token := cognitoTokens(t, client, clientID, "self", cognitoPassword).AccessToken

	request := func(name string) *types.CodeDeliveryDetailsType {
		t.Helper()

		out, err := client.GetUserAttributeVerificationCode(ctx, &cognitoidentityprovider.GetUserAttributeVerificationCodeInput{
			AccessToken: token, AttributeName: aws.String(name),
		})
		if err != nil {
			t.Fatal(err)
		}

		return out.CodeDeliveryDetails
	}
	verify := func(name, code string) error {
		_, err := client.VerifyUserAttribute(ctx, &cognitoidentityprovider.VerifyUserAttributeInput{
			AccessToken: token, AttributeName: aws.String(name), Code: aws.String(code),
		})

		return err
	}
	change := func(name, value string) []types.CodeDeliveryDetailsType {
		t.Helper()

		out, err := client.UpdateUserAttributes(ctx, &cognitoidentityprovider.UpdateUserAttributesInput{
			AccessToken: token, UserAttributes: userAttributes(name, value),
		})
		if err != nil {
			t.Fatal(err)
		}

		return out.CodeDeliveryDetailsList
	}
	verified := func() string { return cognitoAttributes(t, client, poolID, "self")["email_verified"] }

	requested := request("email")
	assertAPIErrorCode(t, verify("email", "000000"), "CodeMismatchException")

	if err := verify("email", cognitoCode); err != nil {
		t.Fatal(err)
	}

	first := verified()

	// The pool verifies addresses, so a new one is sent a code by itself.
	sent := change("email", "second@example.com")
	changed := verified()

	if err := verify("email", cognitoCode); err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name(), map[string]any{
		"requested": requested, "sent": sent, "verified": []string{first, changed, verified()},
	})

	// The pool does not verify numbers, so one is sent a code only on request,
	// which is not good for the number that replaces it.
	change("phone_number", "+12065550100")
	request("phone_number")
	change("phone_number", "+12065550199")
	assertAPIErrorCode(t, verify("phone_number", cognitoCode), "ExpiredCodeException")
}
