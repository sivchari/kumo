//go:build integration

package integration

import (
	"context"
	"strconv"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/iam"
	"github.com/sivchari/golden"
)

// TestIAM_Groups covers membership: group names are not distinguished by case,
// and adding or removing twice changes nothing.
func TestIAM_Groups(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()
	start := time.Now()
	user, group, other := aws.String("iam-group-user"), aws.String("Iam-Group"), aws.String("IAM-GROUP")
	missing := aws.String(iamMissing)
	refused := iamRefusals{}

	createIAMTestUser(t, client, *user)

	created := iamOK[*iam.CreateGroupOutput](t)(client.CreateGroup(ctx, &iam.CreateGroupInput{GroupName: group, Path: aws.String("/iam-group/")}))
	t.Cleanup(func() {
		bg := context.Background()
		_, _ = client.RemoveUserFromGroup(bg, &iam.RemoveUserFromGroupInput{GroupName: group, UserName: user})
		_, _ = client.DeleteGroup(bg, &iam.DeleteGroupInput{GroupName: group})
	})
	golden.New(t, iamIgnore).Assert(t.Name()+"_create", created)
	requireIAMIdentity(t, created.Group.GroupId, "AGPA", created.Group.CreateDate, start)

	add := func(name, member *string) error {
		_, err := client.AddUserToGroup(ctx, &iam.AddUserToGroupInput{GroupName: name, UserName: member})

		return err
	}
	remove := func(name, member *string) error {
		_, err := client.RemoveUserFromGroup(ctx, &iam.RemoveUserFromGroupInput{GroupName: name, UserName: member})

		return err
	}
	// membership is the group and the groups of the user, as IAM reports them.
	membership := func() map[string]any {
		return map[string]any{
			"GetGroup":          iamOK[*iam.GetGroupOutput](t)(client.GetGroup(ctx, &iam.GetGroupInput{GroupName: other})),
			"ListGroupsForUser": iamOK[*iam.ListGroupsForUserOutput](t)(client.ListGroupsForUser(ctx, &iam.ListGroupsForUserInput{UserName: user})),
		}
	}

	for range 2 {
		if err := add(other, user); err != nil {
			t.Fatal(err)
		}
	}

	golden.New(t, iamIgnore).Assert(t.Name()+"_member", membership())

	// A policy read by another spelling of the group names it as it was created.
	inline := aws.String("inline")
	iamOK[*iam.PutGroupPolicyOutput](t)(client.PutGroupPolicy(ctx, &iam.PutGroupPolicyInput{
		GroupName: group, PolicyName: inline, PolicyDocument: aws.String(iamS3ReadPolicy),
	}))
	read := iamOK[*iam.GetGroupPolicyOutput](t)(client.GetGroupPolicy(ctx, &iam.GetGroupPolicyInput{GroupName: other, PolicyName: inline}))

	if got := aws.ToString(read.GroupName); got != *group {
		t.Errorf("group of the policy = %q, want %s", got, *group)
	}

	iamOK[*iam.DeleteGroupPolicyOutput](t)(client.DeleteGroupPolicy(ctx, &iam.DeleteGroupPolicyInput{GroupName: group, PolicyName: inline}))

	_, err := client.CreateGroup(ctx, &iam.CreateGroupInput{GroupName: other})
	refused.add(t, "create_duplicate_by_another_case", err)
	_, err = client.DeleteGroup(ctx, &iam.DeleteGroupInput{GroupName: group})
	refused.add(t, "delete_with_member", err)
	refused.add(t, "add_to_missing_group", add(missing, user))
	refused.add(t, "add_missing_user", add(group, missing))
	refused.add(t, "remove_missing_user", remove(group, missing))
	refused.add(t, "remove_from_missing_group", remove(missing, user))
	_, err = client.ListGroupsForUser(ctx, &iam.ListGroupsForUserInput{UserName: missing})
	refused.add(t, "list_for_missing_user", err)

	for range 2 {
		if err := remove(other, user); err != nil {
			t.Fatal(err)
		}
	}

	golden.New(t, iamIgnore).Assert(t.Name()+"_removed", membership())

	iamOK[*iam.DeleteGroupOutput](t)(client.DeleteGroup(ctx, &iam.DeleteGroupInput{GroupName: other}))
	_, err = client.GetGroup(ctx, &iam.GetGroupInput{GroupName: group})
	refused.add(t, "get_deleted", err)
	_, err = client.DeleteGroup(ctx, &iam.DeleteGroupInput{GroupName: group})
	refused.add(t, "delete_deleted", err)

	golden.New(t).Assert(t.Name()+"_refused", refused)
}

// TestIAM_GroupQuotas fills the two quotas of ten: groups of a user and managed
// policies of a group.
func TestIAM_GroupQuotas(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()
	user := aws.String("iam-quota-user")
	refused := iamRefusals{}

	createIAMTestUser(t, client, *user)

	var groups, policies []*string

	for i := range 11 {
		name := aws.String("iam-quota-" + strconv.Itoa(i))
		groups = append(groups, name)
		policies = append(policies, aws.String(createIAMTestPolicy(t, client, *name, "/iam-quota/")))

		iamOK[*iam.CreateGroupOutput](t)(client.CreateGroup(ctx, &iam.CreateGroupInput{GroupName: name}))
	}

	t.Cleanup(func() {
		bg := context.Background()
		for i, group := range groups {
			_, _ = client.RemoveUserFromGroup(bg, &iam.RemoveUserFromGroupInput{GroupName: group, UserName: user})
			_, _ = client.DetachGroupPolicy(bg, &iam.DetachGroupPolicyInput{GroupName: groups[0], PolicyArn: policies[i]})
		}

		for _, group := range groups {
			_, _ = client.DeleteGroup(bg, &iam.DeleteGroupInput{GroupName: group})
		}
	})

	for i := range groups {
		_, added := client.AddUserToGroup(ctx, &iam.AddUserToGroupInput{GroupName: groups[i], UserName: user})
		_, attached := client.AttachGroupPolicy(ctx, &iam.AttachGroupPolicyInput{GroupName: groups[0], PolicyArn: policies[i]})

		if i < 10 && (added != nil || attached != nil) {
			t.Fatalf("number %d: %v, %v", i+1, added, attached)
		}

		if i == 10 {
			refused.add(t, "eleventh_group", added)
			refused.add(t, "eleventh_policy", attached)
		}
	}

	golden.New(t).Assert(t.Name(), refused)
}
