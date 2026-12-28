//go:build integration

package integration

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cognitoidentityprovider"
	"github.com/aws/aws-sdk-go-v2/service/cognitoidentityprovider/types"
	"github.com/aws/smithy-go"
	"github.com/sivchari/golden"
)

// filterUser is a user of the pool that the filter tests search.
type filterUser struct {
	name       string
	confirmed  bool
	attributes map[string]string
}

// createFilterPool returns the ID of a new pool holding the users to search.
func createFilterPool(t *testing.T, client *cognitoidentityprovider.Client) string {
	t.Helper()

	users := []filterUser{
		{name: "filter-alice", confirmed: true, attributes: map[string]string{
			"email": "alice@example.com", "given_name": "Alice", "family_name": "Reddy",
			"name": `Alice "Al" Reddy`, "phone_number": "+15550001111", "preferred_username": "ally",
		}},
		{name: "filter-Alicia", attributes: map[string]string{
			"email": "Alicia@Example.com", "given_name": "Alicia", "family_name": "Reddy",
		}},
		{name: "filter-bob", attributes: map[string]string{
			"email": "bob@example.org", "given_name": "Bob", "custom:tier": "gold",
		}},
	}

	poolID := createPagingPool(t, client, "test-filter-pool")

	for _, user := range users {
		createFilterUser(t, client, poolID, user)
	}

	return poolID
}

func createFilterUser(t *testing.T, client *cognitoidentityprovider.Client, poolID string, user filterUser) {
	t.Helper()

	attributes := make([]types.AttributeType, 0, len(user.attributes))
	for name, value := range user.attributes {
		attributes = append(attributes, types.AttributeType{Name: aws.String(name), Value: aws.String(value)})
	}

	if _, err := client.AdminCreateUser(t.Context(), &cognitoidentityprovider.AdminCreateUserInput{
		UserPoolId: aws.String(poolID), Username: aws.String(user.name), UserAttributes: attributes,
	}); err != nil {
		t.Fatal(err)
	}

	if !user.confirmed {
		return
	}

	if _, err := client.AdminSetUserPassword(t.Context(), &cognitoidentityprovider.AdminSetUserPasswordInput{
		UserPoolId: aws.String(poolID), Username: aws.String(user.name), Password: aws.String("Passw0rd!"), Permanent: true,
	}); err != nil {
		t.Fatal(err)
	}
}

func filterUserSub(t *testing.T, client *cognitoidentityprovider.Client, poolID, name string) string {
	t.Helper()

	out, err := client.AdminGetUser(t.Context(), &cognitoidentityprovider.AdminGetUserInput{
		UserPoolId: aws.String(poolID), Username: aws.String(name),
	})
	if err != nil {
		t.Fatal(err)
	}

	for _, attribute := range out.UserAttributes {
		if aws.ToString(attribute.Name) == "sub" {
			return aws.ToString(attribute.Value)
		}
	}

	t.Fatalf("user %s has no sub", name)

	return ""
}

func cognitoErrorText(t *testing.T, err error) string {
	t.Helper()

	var apiErr smithy.APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("expected an API error, got %v", err)
	}

	return apiErr.ErrorCode() + ": " + apiErr.ErrorMessage()
}

func TestCognito_ListUsersFilter(t *testing.T) {
	client := newCognitoClient(t)
	poolID := createFilterPool(t, client)

	list := func(filter string) []string {
		out, err := client.ListUsers(t.Context(), &cognitoidentityprovider.ListUsersInput{
			UserPoolId: aws.String(poolID), Filter: aws.String(filter),
		})
		if err != nil {
			t.Fatalf("ListUsers with filter %s: %v", filter, err)
		}

		names := make([]string, 0, len(out.Users))
		for _, user := range out.Users {
			names = append(names, aws.ToString(user.Username))
		}

		return names
	}

	got := map[string][]string{}
	for name, filter := range map[string]string{
		"empty":                        "",
		"email_in_another_case":        `email = "ALICIA@example.com"`,
		"email_prefix":                 `email ^= "ali"`,
		"quoted_name_without_spaces":   `"email"^="bob"`,
		"username_in_another_case":     `username = "filter-alicia"`,
		"username_prefix":              `username ^= "filter-Al"`,
		"given_name":                   `given_name = "bob"`,
		"family_name":                  `family_name = "Reddy"`,
		"phone_number_prefix":          `phone_number ^= "+1555"`,
		"preferred_username":           `preferred_username = "ally"`,
		"name_with_quotes":             `name = "Alice \"Al\" Reddy"`,
		"status_enabled":               `status = "Enabled"`,
		"status_disabled":              `status = "Disabled"`,
		"status_in_another_case":       `status = "enabled"`,
		"user_status_in_another_case":  `cognito:user_status = "confirmed"`,
		"user_status_prefix":           `cognito:user_status ^= "FORCE"`,
		"nobody":                       `email = "nobody@example.com"`,
		"empty_prefix_needs_attribute": `phone_number ^= ""`,
	} {
		got[name] = list(filter)
	}

	got["sub"] = list(fmt.Sprintf("sub = %q", filterUserSub(t, client, poolID, "filter-bob")))

	golden.New(t).Assert(t.Name(), got)
}

func TestCognito_ListUsersFilterPaging(t *testing.T) {
	client := newCognitoClient(t)
	poolID := createFilterPool(t, client)

	list := func(filter string, limit int32, token *string) (*cognitoidentityprovider.ListUsersOutput, error) {
		return client.ListUsers(t.Context(), &cognitoidentityprovider.ListUsersInput{
			UserPoolId: aws.String(poolID), Filter: aws.String(filter), Limit: aws.Int32(limit), PaginationToken: token,
		})
	}

	const filter = `family_name = "Reddy"`

	var (
		pages [][]string
		token *string
		first *string
	)

	for range maxCognitoPages {
		out, err := list(filter, 1, token)
		if err != nil {
			t.Fatal(err)
		}

		page := []string{}
		for _, user := range out.Users {
			page = append(page, aws.ToString(user.Username))
		}

		pages = append(pages, page)

		if token = out.PaginationToken; token == nil {
			break
		}

		first = token
	}

	_, otherFilter := list(`family_name = "Smith"`, 1, first)
	_, noFilter := list("", 1, first)

	golden.New(t).Assert(t.Name(), map[string]any{
		"pages":                   pages,
		"token_of_another_filter": cognitoErrorText(t, otherFilter),
		"token_without_filter":    cognitoErrorText(t, noFilter),
	})
}

func TestCognito_ListUsersFilterErrors(t *testing.T) {
	client := newCognitoClient(t)
	poolID := createFilterPool(t, client)

	got := map[string]string{}
	for name, filter := range map[string]string{
		"unquoted_value":   `email = alice@example.com`,
		"unknown_operator": `email != "alice@example.com"`,
		"two_conditions":   `email = "a" given_name = "b"`,
		"custom_attribute": `custom:tier = "gold"`,
		"unknown":          `address = "x"`,
		"too_long":         `email = "` + strings.Repeat("a", 256) + `"`,
	} {
		_, err := client.ListUsers(t.Context(), &cognitoidentityprovider.ListUsersInput{
			UserPoolId: aws.String(poolID), Filter: aws.String(filter),
		})
		got[name] = cognitoErrorText(t, err)
	}

	golden.New(t).Assert(t.Name(), got)
}
