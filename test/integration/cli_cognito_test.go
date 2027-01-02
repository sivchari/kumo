//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/cognitoidentityprovider"
	"github.com/sivchari/golden"
)

// cliOutput runs the CLI and returns its JSON output as a T.
func cliOutput[T any](t *testing.T, args ...string) *T {
	t.Helper()

	out := new(T)
	if err := json.Unmarshal(runCLI(t, args...), out); err != nil {
		t.Fatalf("kumo %v: %v", args, err)
	}

	return out
}

// A script makes a pool and signs a user in to it with these commands, whose
// list, map and structured flags carry the request.
func TestCLI_CognitoIDP_SignIn(t *testing.T) {
	pool := cliOutput[cognitoidentityprovider.CreateUserPoolOutput](t,
		"cognito-idp", "create-user-pool", "--pool-name", "test-cli-pool", "--auto-verified-attributes", "email")
	poolID := *pool.UserPool.Id
	admin := newCognitoClient(t)

	// The context of runCLI has ended by the time of a cleanup.
	t.Cleanup(func() {
		_, _ = admin.DeleteUserPool(context.Background(), &cognitoidentityprovider.DeleteUserPoolInput{UserPoolId: &poolID})
	})

	client := cliOutput[cognitoidentityprovider.CreateUserPoolClientOutput](t,
		"cognito-idp", "create-user-pool-client", "--user-pool-id", poolID, "--client-name", "cli",
		"--explicit-auth-flows", "ALLOW_USER_PASSWORD_AUTH")
	clientID := *client.UserPoolClient.ClientId

	runCLI(t, "cognito-idp", "sign-up", "--client-id", clientID, "--username", "scripted",
		"--password", cognitoPassword, "--user-attributes", "Name=email,Value=scripted@example.com")
	runCLI(t, "cognito-idp", "confirm-sign-up", "--client-id", clientID, "--username", "scripted",
		"--confirmation-code", cognitoCode)

	signedIn := cliOutput[cognitoidentityprovider.InitiateAuthOutput](t,
		"cognito-idp", "initiate-auth", "--client-id", clientID, "--auth-flow", "USER_PASSWORD_AUTH",
		"--auth-parameters", `{"USERNAME":"scripted","PASSWORD":"`+cognitoPassword+`"}`)

	user := cliOutput[cognitoidentityprovider.GetUserOutput](t,
		"cognito-idp", "get-user", "--access-token", *signedIn.AuthenticationResult.AccessToken)

	runCLI(t, "cognito-idp", "tag-resource", "--resource-arn", *pool.UserPool.Arn, "--tags", `{"env":"dev"}`)
	tags := cliOutput[cognitoidentityprovider.ListTagsForResourceOutput](t,
		"cognito-idp", "list-tags-for-resource", "--resource-arn", *pool.UserPool.Arn)

	attributes := attributeMap(user.UserAttributes)
	delete(attributes, "sub")

	golden.New(t).Assert(t.Name(), map[string]any{
		"username": *user.Username, "attributes": attributes, "tags": tags.Tags,
	})
}
