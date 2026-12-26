//go:build integration

package integration

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cognitoidentityprovider"
	"github.com/sivchari/golden"
)

// maxCognitoPages bounds a pagination loop, so that a token which never ends it
// fails the test instead of hanging it.
const maxCognitoPages = 200

// cognitoListFunc reads one page of a list.
type cognitoListFunc func(t *testing.T, limit *int32, token *string) ([]string, *string, error)

func TestCognito_ListUserPoolsPaging(t *testing.T) {
	const prefix = "test-paging-pool-"

	client := newCognitoClient(t)

	for _, name := range []string{"c", "a", "d"} {
		createPagingPool(t, client, prefix+name)
	}

	list := func(t *testing.T, limit *int32, token *string) ([]string, *string, error) {
		t.Helper()

		out, err := client.ListUserPools(t.Context(), &cognitoidentityprovider.ListUserPoolsInput{
			MaxResults: aws.Int32(aws.ToInt32(limit)), NextToken: token,
		})
		if err != nil {
			return nil, nil, err
		}

		page := make([]string, 0, len(out.UserPools))
		for _, pool := range out.UserPools {
			page = append(page, aws.ToString(pool.Name))
		}

		return page, out.NextToken, nil
	}

	own := func(pages []string) []string {
		names := strings.Split(strings.Join(pages, ","), ",")

		return slices.DeleteFunc(names, func(name string) bool { return !strings.HasPrefix(name, prefix) })
	}

	all := strings.Split(strings.Join(readCognitoPages(t, list, aws.Int32(60)), ","), ",")

	_, token, err := list(t, aws.Int32(int32(slices.Index(all, prefix+"c")+1)), nil)
	if err != nil {
		t.Fatal(err)
	}

	createPagingPool(t, client, prefix+"b")
	createPagingPool(t, client, prefix+"e")

	rest, _, err := list(t, aws.Int32(60), token)
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name(), map[string]any{
		"pagesOfOne":        own(readCognitoPages(t, list, aws.Int32(1))),
		"addedBetweenPages": own([]string{strings.Join(rest, ",")}),
	})

	// MaxResults is required, and at most 60.
	for _, limit := range []int32{0, 61} {
		_, _, err := list(t, aws.Int32(limit), nil)
		assertAPIErrorCode(t, err, "InvalidParameterException")
	}

	_, _, err = list(t, aws.Int32(1), aws.String("not-a-token"))
	assertAPIErrorCode(t, err, "InvalidParameterException")
}

func TestCognito_ListUserPoolClientsPaging(t *testing.T) {
	client := newCognitoClient(t)
	pool := createPagingPool(t, client, "test-paging-clients")
	other := createPagingPool(t, client, "test-paging-clients-other")

	for _, name := range []string{"c", "a", "d"} {
		createPagingPoolClient(t, client, pool, name)
	}

	list := func(poolID string) cognitoListFunc {
		return func(t *testing.T, limit *int32, token *string) ([]string, *string, error) {
			t.Helper()

			out, err := client.ListUserPoolClients(t.Context(), &cognitoidentityprovider.ListUserPoolClientsInput{
				UserPoolId: aws.String(poolID), MaxResults: limit, NextToken: token,
			})
			if err != nil {
				return nil, nil, err
			}

			page := make([]string, 0, len(out.UserPoolClients))
			for _, userPoolClient := range out.UserPoolClients {
				page = append(page, aws.ToString(userPoolClient.ClientName))
			}

			return page, out.NextToken, nil
		}
	}

	readings := readCognitoSizes(t, list(pool), 3)

	first, token, err := list(pool)(t, aws.Int32(2), nil)
	if err != nil {
		t.Fatal(err)
	}

	createPagingPoolClient(t, client, pool, "b")
	createPagingPoolClient(t, client, pool, "e")

	rest, _, err := list(pool)(t, nil, token)
	if err != nil {
		t.Fatal(err)
	}

	readings["addedBetweenPages"] = []string{strings.Join(first, ","), strings.Join(rest, ",")}

	golden.New(t).Assert(t.Name(), readings)

	assertCognitoListErrors(t, list(pool), 0)

	_, _, err = list(other)(t, aws.Int32(1), token)
	assertAPIErrorCode(t, err, "InvalidParameterException")
}

func TestCognito_ListUsersPaging(t *testing.T) {
	client := newCognitoClient(t)
	pool := createPagingPool(t, client, "test-paging-users")
	other := createPagingPool(t, client, "test-paging-users-other")

	for _, name := range []string{"c", "a", "d"} {
		createPagingUser(t, client, pool, name)
	}

	list := func(poolID string) cognitoListFunc {
		return func(t *testing.T, limit *int32, token *string) ([]string, *string, error) {
			t.Helper()

			out, err := client.ListUsers(t.Context(), &cognitoidentityprovider.ListUsersInput{
				UserPoolId: aws.String(poolID), Limit: limit, PaginationToken: token,
			})
			if err != nil {
				return nil, nil, err
			}

			page := make([]string, 0, len(out.Users))
			for _, user := range out.Users {
				page = append(page, aws.ToString(user.Username))
			}

			return page, out.PaginationToken, nil
		}
	}

	readings := readCognitoSizes(t, list(pool), 3)
	// ListUsers documents 0 as a valid Limit.
	readings["limitZero"] = readCognitoPages(t, list(pool), aws.Int32(0))

	first, token, err := list(pool)(t, aws.Int32(2), nil)
	if err != nil {
		t.Fatal(err)
	}

	createPagingUser(t, client, pool, "b")
	createPagingUser(t, client, pool, "e")

	rest, _, err := list(pool)(t, nil, token)
	if err != nil {
		t.Fatal(err)
	}

	readings["addedBetweenPages"] = []string{strings.Join(first, ","), strings.Join(rest, ",")}

	golden.New(t).Assert(t.Name(), readings)

	assertCognitoListErrors(t, list(pool), -1)

	_, _, err = list(other)(t, aws.Int32(1), token)
	assertAPIErrorCode(t, err, "InvalidParameterException")
}

// readCognitoSizes reads a list of count items with pages around that size.
func readCognitoSizes(t *testing.T, list cognitoListFunc, count int32) map[string][]string {
	t.Helper()

	readings := map[string][]string{}

	for name, limit := range map[string]int32{
		"pagesOfOne": 1, "oneMoreThanPage": count - 1, "exactPage": count, "largestPage": 60,
	} {
		readings[name] = readCognitoPages(t, list, aws.Int32(limit))
	}

	readings["noLimit"] = readCognitoPages(t, list, nil)

	return readings
}

// assertCognitoListErrors checks that a list refuses a limit outside its range
// and a token it did not issue.
func assertCognitoListErrors(t *testing.T, list cognitoListFunc, belowRange int32) {
	t.Helper()

	for _, limit := range []int32{belowRange, 61} {
		_, _, err := list(t, aws.Int32(limit), nil)
		assertAPIErrorCode(t, err, "InvalidParameterException")
	}

	_, _, err := list(t, nil, aws.String("not-a-token"))
	assertAPIErrorCode(t, err, "InvalidParameterException")
}

// readCognitoPages follows the tokens to the end and returns each page.
func readCognitoPages(t *testing.T, list cognitoListFunc, limit *int32) []string {
	t.Helper()

	var (
		pages []string
		token *string
	)

	for len(pages) < maxCognitoPages {
		page, next, err := list(t, limit, token)
		if err != nil {
			t.Fatal(err)
		}

		pages = append(pages, strings.Join(page, ","))

		if next == nil {
			break
		}

		token = next
	}

	return pages
}

// createPagingPool creates a pool that is deleted with the test, since the
// golden of TestCognito_ListUserPools lists every pool.
func createPagingPool(t *testing.T, client *cognitoidentityprovider.Client, name string) string {
	t.Helper()

	out, err := client.CreateUserPool(t.Context(), &cognitoidentityprovider.CreateUserPoolInput{
		PoolName: aws.String(name),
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

func createPagingPoolClient(t *testing.T, client *cognitoidentityprovider.Client, poolID, name string) {
	t.Helper()

	_, err := client.CreateUserPoolClient(t.Context(), &cognitoidentityprovider.CreateUserPoolClientInput{
		UserPoolId: aws.String(poolID), ClientName: aws.String(name),
	})
	if err != nil {
		t.Fatal(err)
	}
}

func createPagingUser(t *testing.T, client *cognitoidentityprovider.Client, poolID, name string) {
	t.Helper()

	_, err := client.AdminCreateUser(t.Context(), &cognitoidentityprovider.AdminCreateUserInput{
		UserPoolId: aws.String(poolID), Username: aws.String(name),
	})
	if err != nil {
		t.Fatal(err)
	}
}
