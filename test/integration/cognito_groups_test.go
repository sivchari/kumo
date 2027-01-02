//go:build integration

package integration

import (
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cognitoidentityprovider"
	"github.com/sivchari/golden"
)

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
