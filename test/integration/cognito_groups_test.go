//go:build integration

package integration

import (
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cognitoidentityprovider"
	"github.com/aws/aws-sdk-go-v2/service/cognitoidentityprovider/types"
	"github.com/sivchari/golden"
)

// TestCognito_GroupClaims checks that tokens name the groups of the user, and
// the role of the group with the highest precedence as the preferred one.
func TestCognito_GroupClaims(t *testing.T) {
	t.Parallel()

	client := newCognitoClient(t)
	ctx := t.Context()
	poolID := createCognitoPool(t, client, &cognitoidentityprovider.CreateUserPoolInput{})
	clientID := createCognitoClientID(t, client, poolID)

	createCognitoUser(t, client, poolID, "member")
	confirmCognitoUser(t, client, poolID, "member")

	for _, group := range []struct {
		name, role string
		precedence int32
	}{
		{name: "readers", role: "arn:aws:iam::000000000000:role/read", precedence: 10},
		{name: "writers", role: "arn:aws:iam::000000000000:role/write", precedence: 1},
	} {
		if _, err := client.CreateGroup(ctx, &cognitoidentityprovider.CreateGroupInput{
			UserPoolId: aws.String(poolID), GroupName: aws.String(group.name),
			RoleArn: aws.String(group.role), Precedence: aws.Int32(group.precedence),
		}); err != nil {
			t.Fatal(err)
		}

		if _, err := client.AdminAddUserToGroup(ctx, &cognitoidentityprovider.AdminAddUserToGroupInput{
			UserPoolId: aws.String(poolID), GroupName: aws.String(group.name), Username: aws.String("member"),
		}); err != nil {
			t.Fatal(err)
		}
	}

	tokens := cognitoTokens(t, client, clientID, "member", cognitoPassword)
	id, access := tokenClaims(t, tokens.IdToken), tokenClaims(t, tokens.AccessToken)

	output := golden.New(t)
	output.Assert(t.Name()+"_id", map[string]any{
		"groups": id["cognito:groups"], "roles": id["cognito:roles"], "preferred": id["cognito:preferred_role"],
	})
	output.Assert(t.Name()+"_access", map[string]any{"groups": access["cognito:groups"]})

	if _, err := client.AdminRemoveUserFromGroup(ctx, &cognitoidentityprovider.AdminRemoveUserFromGroupInput{
		UserPoolId: aws.String(poolID), GroupName: aws.String("writers"), Username: aws.String("member"),
	}); err != nil {
		t.Fatal(err)
	}

	// A refresh names the groups that the user has by then.
	refreshed, err := client.InitiateAuth(ctx, &cognitoidentityprovider.InitiateAuthInput{
		ClientId: aws.String(clientID), AuthFlow: types.AuthFlowTypeRefreshTokenAuth,
		AuthParameters: map[string]string{"REFRESH_TOKEN": aws.ToString(tokens.RefreshToken)},
	})
	if err != nil {
		t.Fatal(err)
	}

	claims := tokenClaims(t, refreshed.AuthenticationResult.IdToken)
	if claims["cognito:preferred_role"] != "arn:aws:iam::000000000000:role/read" {
		t.Errorf("preferred role after leaving writers = %v", claims["cognito:preferred_role"])
	}
}

// TestCognito_Groups checks that groups are created, changed, listed and
// deleted, and that users join and leave them.
func TestCognito_Groups(t *testing.T) {
	t.Parallel()

	client := newCognitoClient(t)
	ctx := t.Context()
	poolID := createCognitoPool(t, client, &cognitoidentityprovider.CreateUserPoolInput{})
	output := golden.New(t, golden.WithIgnoreFields("UserPoolId", "CreationDate", "LastModifiedDate", "ResultMetadata"))

	created, err := client.CreateGroup(ctx, &cognitoidentityprovider.CreateGroupInput{
		UserPoolId: aws.String(poolID), GroupName: aws.String("admins"),
		Description: aws.String("they administer"), Precedence: aws.Int32(1),
		RoleArn: aws.String("arn:aws:iam::000000000000:role/admins"),
	})
	if err != nil {
		t.Fatal(err)
	}

	output.Assert(t.Name()+"_create", created)

	_, err = client.CreateGroup(ctx, &cognitoidentityprovider.CreateGroupInput{
		UserPoolId: aws.String(poolID), GroupName: aws.String("admins"),
	})
	assertAPIErrorCode(t, err, "GroupExistsException")

	updated, err := client.UpdateGroup(ctx, &cognitoidentityprovider.UpdateGroupInput{
		UserPoolId: aws.String(poolID), GroupName: aws.String("admins"), Precedence: aws.Int32(0),
	})
	if err != nil {
		t.Fatal(err)
	}

	output.Assert(t.Name()+"_update", updated)

	createCognitoUser(t, client, poolID, "member")

	add := &cognitoidentityprovider.AdminAddUserToGroupInput{
		UserPoolId: aws.String(poolID), GroupName: aws.String("admins"), Username: aws.String("member"),
	}
	if _, err := client.AdminAddUserToGroup(ctx, add); err != nil {
		t.Fatal(err)
	}

	groupsOfMember := func() []string {
		t.Helper()

		out, err := client.AdminListGroupsForUser(ctx, &cognitoidentityprovider.AdminListGroupsForUserInput{
			UserPoolId: aws.String(poolID), Username: aws.String("member"),
		})
		if err != nil {
			t.Fatal(err)
		}

		var names []string
		for _, group := range out.Groups {
			names = append(names, aws.ToString(group.GroupName))
		}

		return names
	}

	members, err := client.ListUsersInGroup(ctx, &cognitoidentityprovider.ListUsersInGroupInput{
		UserPoolId: aws.String(poolID), GroupName: aws.String("admins"),
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(members.Users) != 1 || aws.ToString(members.Users[0].Username) != "member" {
		t.Errorf("members = %+v, want member", members.Users)
	}

	if got := groupsOfMember(); len(got) != 1 || got[0] != "admins" {
		t.Errorf("groups of member = %v, want admins", got)
	}

	if _, err := client.AdminRemoveUserFromGroup(ctx, &cognitoidentityprovider.AdminRemoveUserFromGroupInput{
		UserPoolId: aws.String(poolID), GroupName: aws.String("admins"), Username: aws.String("member"),
	}); err != nil {
		t.Fatal(err)
	}

	if got := groupsOfMember(); got != nil {
		t.Errorf("groups after leaving = %v, want none", got)
	}

	if _, err := client.AdminAddUserToGroup(ctx, add); err != nil {
		t.Fatal(err)
	}

	if _, err := client.DeleteGroup(ctx, &cognitoidentityprovider.DeleteGroupInput{
		UserPoolId: aws.String(poolID), GroupName: aws.String("admins"),
	}); err != nil {
		t.Fatal(err)
	}

	if got := groupsOfMember(); got != nil {
		t.Errorf("groups after the group is deleted = %v, want none", got)
	}

	_, err = client.GetGroup(ctx, &cognitoidentityprovider.GetGroupInput{
		UserPoolId: aws.String(poolID), GroupName: aws.String("admins"),
	})
	assertAPIErrorCode(t, err, "ResourceNotFoundException")
}
