//go:build integration

package integration

import (
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cognitoidentityprovider"
	"github.com/aws/aws-sdk-go-v2/service/cognitoidentityprovider/types"
	"github.com/sivchari/golden"
)

// TestCognito_RequiredAttributes checks that users of a pool with a required
// attribute give it when they sign up, or else when they replace their
// temporary password, and cannot delete it.
func TestCognito_RequiredAttributes(t *testing.T) {
	t.Parallel()

	client := newCognitoClient(t)
	ctx := t.Context()
	poolID := createCognitoPool(t, client, &cognitoidentityprovider.CreateUserPoolInput{
		Schema: []types.SchemaAttributeType{{Name: aws.String("name"), Required: aws.Bool(true)}},
	})
	clientID := createCognitoClientID(t, client, poolID)

	_, err := signUpCognitoUser(ctx, client, clientID, "nameless")
	assertAPIErrorCode(t, err, "InvalidParameterException")

	if _, err := signUpCognitoUser(ctx, client, clientID, "named", "name", "Named"); err != nil {
		t.Fatal(err)
	}

	// An administrator may leave it for the user to give.
	if _, err := client.AdminCreateUser(ctx, &cognitoidentityprovider.AdminCreateUserInput{
		UserPoolId: aws.String(poolID), Username: aws.String("invited"), TemporaryPassword: aws.String(cognitoPassword),
	}); err != nil {
		t.Fatal(err)
	}

	challenge, err := signInCognitoUser(ctx, client, clientID, "invited", cognitoPassword)
	if err != nil {
		t.Fatal(err)
	}

	answer := func(attributes map[string]string) (*cognitoidentityprovider.RespondToAuthChallengeOutput, error) {
		responses := map[string]string{"USERNAME": "invited", "NEW_PASSWORD": "Chosen123!"}
		for name, value := range attributes {
			responses[name] = value
		}

		return client.RespondToAuthChallenge(ctx, &cognitoidentityprovider.RespondToAuthChallengeInput{
			ClientId: aws.String(clientID), ChallengeName: types.ChallengeNameTypeNewPasswordRequired,
			Session: challenge.Session, ChallengeResponses: responses,
		})
	}

	_, err = answer(nil)
	assertAPIErrorCode(t, err, "InvalidParameterException")

	answered, err := answer(map[string]string{"userAttributes.name": "Invited"})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name(), challenge.ChallengeParameters["requiredAttributes"])

	_, err = client.DeleteUserAttributes(ctx, &cognitoidentityprovider.DeleteUserAttributesInput{
		AccessToken: answered.AuthenticationResult.AccessToken, UserAttributeNames: []string{"name"},
	})
	assertAPIErrorCode(t, err, "InvalidParameterException")

	_, err = client.CreateUserPool(ctx, &cognitoidentityprovider.CreateUserPoolInput{
		PoolName: aws.String("test-required-custom"),
		Schema:   []types.SchemaAttributeType{{Name: aws.String("tenant"), Required: aws.Bool(true)}},
	})
	assertAPIErrorCode(t, err, "InvalidParameterException")
}
