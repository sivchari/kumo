//go:build integration

package integration

import (
	"maps"
	"slices"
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

func TestCognito_Schema(t *testing.T) {
	client := newCognitoClient(t)
	poolID := createCognitoPool(t, client, &cognitoidentityprovider.CreateUserPoolInput{
		Schema: []types.SchemaAttributeType{
			{Name: aws.String("email"), Required: aws.Bool(true), Mutable: aws.Bool(true)},
			{
				Name: aws.String("department"), AttributeDataType: types.AttributeDataTypeString, Mutable: aws.Bool(true),
				StringAttributeConstraints: &types.StringAttributeConstraintsType{MaxLength: aws.String("10")},
			},
		},
		AliasAttributes: []types.AliasAttributeType{types.AliasAttributeTypePreferredUsername},
	})
	pool := describeCognitoPool(t, client, poolID)

	if want := []types.AliasAttributeType{types.AliasAttributeTypePreferredUsername}; !slices.Equal(pool.AliasAttributes, want) {
		t.Errorf("AliasAttributes = %v, want %v", pool.AliasAttributes, want)
	}

	schema := map[string]types.SchemaAttributeType{}
	for _, attribute := range pool.SchemaAttributes {
		schema[aws.ToString(attribute.Name)] = attribute
	}

	custom := schema["custom:department"]
	if custom.StringAttributeConstraints == nil || aws.ToString(custom.StringAttributeConstraints.MaxLength) != "10" {
		t.Errorf("custom:department = %+v, want it with a maximum length of 10", custom)
	}

	if !aws.ToBool(schema["email"].Required) || schema["sub"].Name == nil {
		t.Errorf("email required = %v and sub declared = %v, want both",
			aws.ToBool(schema["email"].Required), schema["sub"].Name != nil)
	}
}

func TestCognito_CaseInsensitiveUsernames(t *testing.T) {
	client := newCognitoClient(t)
	ctx := t.Context()
	insensitive := &types.UsernameConfigurationType{CaseSensitive: aws.Bool(false)}
	newPool := func(attributes ...types.UsernameAttributeType) (poolID, clientID string) {
		poolID = createCognitoPool(t, client, &cognitoidentityprovider.CreateUserPoolInput{
			UsernameAttributes: attributes, UsernameConfiguration: insensitive,
		})

		return poolID, createCognitoClientID(t, client, poolID)
	}
	poolID, clientID := newPool()
	emailPool, emailClient := newPool(types.UsernameAttributeTypeEmail)

	config := describeCognitoPool(t, client, poolID).UsernameConfiguration
	if config == nil || aws.ToBool(config.CaseSensitive) {
		t.Errorf("pool has username configuration %+v, want one that is not case sensitive", config)
	}

	createCognitoUser(t, client, poolID, "Alice")
	confirmCognitoUser(t, client, poolID, "ALICE")

	user, err := client.AdminGetUser(ctx, &cognitoidentityprovider.AdminGetUserInput{
		UserPoolId: aws.String(poolID), Username: aws.String("aliCE"),
	})
	if err != nil {
		t.Fatal(err)
	}

	if got := aws.ToString(user.Username); got != "alice" {
		t.Errorf("Username = %s, want alice", got)
	}

	if _, err := signInCognitoUser(ctx, client, clientID, "aLICE", cognitoPassword); err != nil {
		t.Errorf("signing in with other capitals: %v", err)
	}

	_, err = signUpCognitoUser(ctx, client, clientID, "alicE")
	assertAPIErrorCode(t, err, "UsernameExistsException")

	createCognitoUser(t, client, emailPool, "Bob@Example.com")
	confirmCognitoUser(t, client, emailPool, "bob@example.com")

	if _, err := signInCognitoUser(ctx, client, emailClient, "BOB@EXAMPLE.COM", cognitoPassword); err != nil {
		t.Errorf("signing in with an address in other capitals: %v", err)
	}

	_, err = signUpCognitoUser(ctx, client, emailClient, "bob@EXAMPLE.com")
	assertAPIErrorCode(t, err, "UsernameExistsException")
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
