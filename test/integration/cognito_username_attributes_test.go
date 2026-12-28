//go:build integration

package integration

import (
	"context"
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

	create := func(poolID, username string, attributes ...types.AttributeType) {
		if _, err := client.AdminCreateUser(t.Context(), &cognitoidentityprovider.AdminCreateUserInput{
			UserPoolId: aws.String(poolID), Username: aws.String(username), UserAttributes: attributes,
		}); err != nil {
			t.Fatal(err)
		}
	}

	create(emailPool, "created@example.com", types.AttributeType{Name: aws.String("name"), Value: aws.String("Created")})
	create(emailPool, "replaced@example.com",
		types.AttributeType{Name: aws.String("email"), Value: aws.String("other@example.com")})
	create(emailPool, "+15550002222")
	create(phonePool, "+15550003333")
	create(plainPool, "plain@example.com")

	if _, err := client.SignUp(t.Context(), &cognitoidentityprovider.SignUpInput{
		ClientId: aws.String(createPagingPoolClient(t, client, emailPool, "test-username-attribute-client")),
		Username: aws.String("signed-up@example.com"), Password: aws.String("Passw0rd!"),
	}); err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name(), map[string]map[string]map[string]string{
		"email pool":                 usersWithAttributes(t, client, emailPool, ""),
		"email pool filtered":        usersWithAttributes(t, client, emailPool, `email = "created@example.com"`),
		"email pool after SignUp":    usersWithAttributes(t, client, emailPool, `email ^= "signed-up@"`),
		"phone number pool filtered": usersWithAttributes(t, client, phonePool, `phone_number = "+15550003333"`),
		"pool without them":          usersWithAttributes(t, client, plainPool, ""),
	})
}
