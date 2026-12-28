//go:build integration

package integration

import (
	"context"
	"errors"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cognitoidentityprovider"
	"github.com/aws/aws-sdk-go-v2/service/cognitoidentityprovider/types"
	"github.com/sivchari/golden"
)

// createUsernameAttributePool returns the ID of a new pool that signs users in
// by the given attributes, or by their username without any.
func createUsernameAttributePool(t *testing.T, client *cognitoidentityprovider.Client, attributes ...types.UsernameAttributeType) string {
	t.Helper()

	out, err := client.CreateUserPool(t.Context(), &cognitoidentityprovider.CreateUserPoolInput{
		PoolName: aws.String("test-username-attribute-pool"), UsernameAttributes: attributes,
	})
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

// usersWithAttributes returns the users that the filter selects, each with its
// attributes other than sub.
func usersWithAttributes(t *testing.T, client *cognitoidentityprovider.Client, poolID, filter string) map[string]map[string]string {
	t.Helper()

	out, err := client.ListUsers(t.Context(), &cognitoidentityprovider.ListUsersInput{
		UserPoolId: aws.String(poolID), Filter: aws.String(filter),
	})
	if err != nil {
		t.Fatalf("ListUsers with filter %s: %v", filter, err)
	}

	users := map[string]map[string]string{}

	for _, user := range out.Users {
		attributes := map[string]string{}

		for _, attribute := range user.Attributes {
			if name := aws.ToString(attribute.Name); name != "sub" {
				attributes[name] = aws.ToString(attribute.Value)
			}
		}

		users[aws.ToString(user.Username)] = attributes
	}

	return users
}

func TestCognito_UsernameAttributes(t *testing.T) {
	client := newCognitoClient(t)
	emailPool := createUsernameAttributePool(t, client, types.UsernameAttributeTypeEmail)
	phonePool := createUsernameAttributePool(t, client, types.UsernameAttributeTypePhoneNumber)
	plainPool := createUsernameAttributePool(t, client)

	signUp := func(poolID, username string) error {
		_, err := client.SignUp(t.Context(), &cognitoidentityprovider.SignUpInput{
			ClientId: aws.String(createPagingPoolClient(t, client, poolID, "test-username-attribute-client")),
			Username: aws.String(username), Password: aws.String("Passw0rd!"),
		})

		return err
	}

	for poolID, username := range map[string]string{
		emailPool: "signed-up@example.com", phonePool: "+15550003333", plainPool: "plain@example.com",
	} {
		if err := signUp(poolID, username); err != nil {
			t.Fatalf("SignUp %s: %v", username, err)
		}
	}

	var invalid *types.InvalidParameterException
	if err := signUp(emailPool, "no-address"); !errors.As(err, &invalid) {
		t.Errorf("SignUp with a username in neither form: error = %v, want InvalidParameterException", err)
	}

	// AdminCreateUser stores only the attributes it is given.
	if _, err := client.AdminCreateUser(t.Context(), &cognitoidentityprovider.AdminCreateUserInput{
		UserPoolId: aws.String(emailPool), Username: aws.String("created@example.com"),
		UserAttributes: []types.AttributeType{{Name: aws.String("name"), Value: aws.String("Created")}},
	}); err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name(), map[string]map[string]map[string]string{
		"email pool":                 usersWithAttributes(t, client, emailPool, ""),
		"email pool filtered":        usersWithAttributes(t, client, emailPool, `email = "signed-up@example.com"`),
		"phone number pool filtered": usersWithAttributes(t, client, phonePool, `phone_number = "+15550003333"`),
		"pool without them":          usersWithAttributes(t, client, plainPool, ""),
	})
}
