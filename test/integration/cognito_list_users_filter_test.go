//go:build integration

package integration

import (
	"slices"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cognitoidentityprovider"
)

// What a filter selects is tested in the service; this checks that ListUsers
// applies it.
func TestCognito_ListUsersFilter(t *testing.T) {
	client := newCognitoClient(t)
	poolID := createCognitoPool(t, client, &cognitoidentityprovider.CreateUserPoolInput{})

	createCognitoUser(t, client, poolID, "alice", "email", "Alice@example.com")
	createCognitoUser(t, client, poolID, "alicia", "email", "alicia@example.com")
	createCognitoUser(t, client, poolID, "bob", "email", "bob@example.com")

	list := func(filter string, limit int32, token *string) ([]string, *string, error) {
		out, err := client.ListUsers(t.Context(), &cognitoidentityprovider.ListUsersInput{
			UserPoolId: aws.String(poolID), Filter: aws.String(filter), Limit: aws.Int32(limit), PaginationToken: token,
		})
		if err != nil {
			return nil, nil, err
		}

		names := []string{}
		for _, user := range out.Users {
			names = append(names, aws.ToString(user.Username))
		}

		return names, out.PaginationToken, nil
	}

	const filter = `email ^= "ali"`

	first, token, err := list(filter, 1, nil)
	if err != nil {
		t.Fatal(err)
	}

	rest, next, err := list(filter, 1, token)
	if err != nil {
		t.Fatal(err)
	}

	if got := slices.Concat(first, rest); !slices.Equal(got, []string{"alice", "alicia"}) || next != nil {
		t.Errorf("pages of %s gave %v and token %v, want alice and alicia", filter, got, aws.ToString(next))
	}

	// A token goes on with the filter that it was issued for only.
	_, _, err = list("", 1, token)
	assertAPIErrorCode(t, err, "InvalidParameterException")

	_, _, err = list(`custom:tier = "gold"`, 1, nil)
	assertAPIErrorCode(t, err, "InvalidParameterException")
}
