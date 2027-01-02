//go:build integration

package integration

import (
	"maps"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cognitoidentityprovider"
	"github.com/aws/aws-sdk-go-v2/service/cognitoidentityprovider/types"
)

func describeCognitoPool(t *testing.T, client *cognitoidentityprovider.Client, poolID string) *types.UserPoolType {
	t.Helper()

	out, err := client.DescribeUserPool(t.Context(), &cognitoidentityprovider.DescribeUserPoolInput{UserPoolId: aws.String(poolID)})
	if err != nil {
		t.Fatal(err)
	}

	return out.UserPool
}

func TestCognito_DeletionProtection(t *testing.T) {
	client := newCognitoClient(t)
	ctx := t.Context()
	tags := map[string]string{"team": "identity"}
	poolID := createCognitoPool(t, client, &cognitoidentityprovider.CreateUserPoolInput{
		UserPoolTags: tags, DeletionProtection: types.DeletionProtectionTypeActive,
	})
	remove := func() error {
		_, err := client.DeleteUserPool(ctx, &cognitoidentityprovider.DeleteUserPoolInput{UserPoolId: aws.String(poolID)})

		return err
	}

	pool := describeCognitoPool(t, client, poolID)
	if !maps.Equal(pool.UserPoolTags, tags) || pool.DeletionProtection != types.DeletionProtectionTypeActive {
		t.Errorf("pool has tags %v and deletion protection %s, want %v and ACTIVE", pool.UserPoolTags, pool.DeletionProtection, tags)
	}

	assertAPIErrorCode(t, remove(), "InvalidParameterException")
	describeCognitoPool(t, client, poolID)

	// Leaving the protection out of an update turns it off, as for any setting.
	if _, err := client.UpdateUserPool(ctx, &cognitoidentityprovider.UpdateUserPoolInput{
		UserPoolId: aws.String(poolID),
	}); err != nil {
		t.Fatal(err)
	}

	if err := remove(); err != nil {
		t.Errorf("DeleteUserPool of an unprotected pool: %v", err)
	}
}
