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

// Pools and clients are listed in the order of their IDs, which are random, so
// these tests compare them in Go rather than with a golden file of names.
func TestCognito_ListUserPoolsPaging(t *testing.T) {
	const prefix = "test-paging-pool-"

	client := newCognitoClient(t)

	var mine []string

	create := func(names ...string) {
		for _, name := range names {
			mine = append(mine, createPagingPool(t, client, prefix+name))
		}

		slices.Sort(mine)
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
			page = append(page, aws.ToString(pool.Id))
		}

		return page, out.NextToken, nil
	}

	// Other tests leave pools behind.
	own := func(ids []string) []string {
		return slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return !slices.Contains(mine, id) })
	}

	create("c", "a", "d")

	all := splitCognitoPages(readCognitoPages(t, list, aws.Int32(1)))
	assertCognitoIDs(t, "pages of one", own(all), mine)

	if !slices.IsSorted(all) {
		t.Errorf("pools are not in ID order: %v", all)
	}

	last := mine[1]

	_, token, err := list(t, aws.Int32(int32(slices.Index(all, last)+1)), nil)
	if err != nil {
		t.Fatal(err)
	}

	create("b", "e")

	rest, _, err := list(t, aws.Int32(60), token)
	if err != nil {
		t.Fatal(err)
	}

	assertCognitoIDs(t, "added between pages", own(rest), mine[slices.Index(mine, last)+1:])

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

	var ids []string

	create := func(names ...string) {
		for _, name := range names {
			ids = append(ids, createPagingPoolClient(t, client, pool, name))
		}

		slices.Sort(ids)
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
				page = append(page, aws.ToString(userPoolClient.ClientId))
			}

			return page, out.NextToken, nil
		}
	}

	create("c", "a", "d")

	sizes := map[string][]int{}

	for name, pages := range readCognitoSizes(t, list(pool), 3) {
		assertCognitoIDs(t, name, splitCognitoPages(pages), ids)

		for _, page := range pages {
			sizes[name] = append(sizes[name], len(splitCognitoPages([]string{page})))
		}
	}

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), sizes)

	first, token, err := list(pool)(t, aws.Int32(2), nil)
	if err != nil {
		t.Fatal(err)
	}

	assertCognitoIDs(t, "first page", first, ids[:2])

	create("b", "e")

	rest, _, err := list(pool)(t, nil, token)
	if err != nil {
		t.Fatal(err)
	}

	assertCognitoIDs(t, "added between pages", rest, ids[slices.Index(ids, first[len(first)-1])+1:])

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

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), readings)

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

func assertCognitoIDs(t *testing.T, reading string, got, want []string) {
	t.Helper()

	if !slices.Equal(got, want) {
		t.Errorf("%s: got %v, want %v", reading, got, want)
	}
}

// splitCognitoPages returns the items of the pages in the order read.
func splitCognitoPages(pages []string) []string {
	return strings.Split(strings.Join(pages, ","), ",")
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

func createPagingPoolClient(t *testing.T, client *cognitoidentityprovider.Client, poolID, name string) string {
	t.Helper()

	out, err := client.CreateUserPoolClient(t.Context(), &cognitoidentityprovider.CreateUserPoolClientInput{
		UserPoolId: aws.String(poolID), ClientName: aws.String(name),
	})
	if err != nil {
		t.Fatal(err)
	}

	return aws.ToString(out.UserPoolClient.ClientId)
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
