//go:build integration

package integration

import (
	"context"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/iam"
	"github.com/aws/aws-sdk-go-v2/service/iam/types"
	"github.com/sivchari/golden"
)

// TestIAM_UpdateGroup renames and moves a group, which keeps its members and
// its policies.
func TestIAM_UpdateGroup(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()
	user := aws.String("iam-update-group-user")
	old, renamed, other := aws.String("iam-update-group-old"), aws.String("iam-update-group-new"), aws.String("iam-update-group-other")
	spelled := aws.String("IAM-Update-Group-New")
	inline := aws.String("inline")
	refused := iamRefusals{}

	createIAMTestUser(t, client, *user)
	policy := aws.String(createIAMTestPolicy(t, client, "iam-update-group-policy", "/"))

	t.Cleanup(func() {
		bg := context.Background()
		for _, group := range []*string{old, renamed, other} {
			_, _ = client.RemoveUserFromGroup(bg, &iam.RemoveUserFromGroupInput{GroupName: group, UserName: user})
			_, _ = client.DetachGroupPolicy(bg, &iam.DetachGroupPolicyInput{GroupName: group, PolicyArn: policy})
			_, _ = client.DeleteGroupPolicy(bg, &iam.DeleteGroupPolicyInput{GroupName: group, PolicyName: inline})
			_, _ = client.DeleteGroup(bg, &iam.DeleteGroupInput{GroupName: group})
		}
	})

	for _, group := range []*string{old, other} {
		iamOK[*iam.CreateGroupOutput](t)(client.CreateGroup(ctx, &iam.CreateGroupInput{GroupName: group}))
	}

	iamOK[*iam.AddUserToGroupOutput](t)(client.AddUserToGroup(ctx, &iam.AddUserToGroupInput{GroupName: old, UserName: user}))
	iamOK[*iam.AttachGroupPolicyOutput](t)(client.AttachGroupPolicy(ctx, &iam.AttachGroupPolicyInput{GroupName: old, PolicyArn: policy}))
	iamOK[*iam.PutGroupPolicyOutput](t)(client.PutGroupPolicy(ctx, &iam.PutGroupPolicyInput{
		GroupName: old, PolicyName: inline, PolicyDocument: aws.String(iamS3ReadPolicy),
	}))

	_, err := client.UpdateGroup(ctx, &iam.UpdateGroupInput{GroupName: old, NewGroupName: aws.String("IAM-UPDATE-GROUP-OTHER")})
	refused.add(t, "onto_another_group", err)

	iamOK[*iam.UpdateGroupOutput](t)(client.UpdateGroup(ctx, &iam.UpdateGroupInput{
		GroupName: old, NewGroupName: renamed, NewPath: aws.String("/iam-update-group/"),
	}))
	// A group may take another spelling of its own name.
	iamOK[*iam.UpdateGroupOutput](t)(client.UpdateGroup(ctx, &iam.UpdateGroupInput{GroupName: renamed, NewGroupName: spelled}))

	got := iamOK[*iam.GetGroupOutput](t)(client.GetGroup(ctx, &iam.GetGroupInput{GroupName: renamed}))
	golden.New(t, iamIgnore).Assert(t.Name()+"_get", got)

	attached := iamOK[*iam.ListAttachedGroupPoliciesOutput](t)(client.ListAttachedGroupPolicies(ctx, &iam.ListAttachedGroupPoliciesInput{GroupName: renamed}))
	golden.New(t, iamIgnore).Assert(t.Name()+"_attached", attached)

	iamOK[*iam.GetGroupPolicyOutput](t)(client.GetGroupPolicy(ctx, &iam.GetGroupPolicyInput{GroupName: renamed, PolicyName: inline}))

	_, err = client.GetGroup(ctx, &iam.GetGroupInput{GroupName: old})
	refused.add(t, "old_name", err)
	_, err = client.UpdateGroup(ctx, &iam.UpdateGroupInput{GroupName: old, NewPath: aws.String("/")})
	refused.add(t, "missing_group", err)
	_, err = client.UpdateGroup(ctx, &iam.UpdateGroupInput{GroupName: renamed, NewGroupName: aws.String("bad name!")})
	refused.add(t, "bad_name", err)
	golden.New(t).Assert(t.Name()+"_refused", refused)
}

// TestIAM_ListEntitiesForPolicy lists who a policy applies to, as a permissions
// policy or as a permissions boundary.
func TestIAM_ListEntitiesForPolicy(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()
	user, bounded := aws.String("iam-entities-user"), aws.String("iam-entities-bounded")
	role, group := aws.String("iam-entities-role"), aws.String("iam-entities-group")
	path := aws.String("/iam-entities/")
	refused := iamRefusals{}

	arn := aws.String(createIAMTestPolicy(t, client, "iam-entities-policy", "/"))

	t.Cleanup(func() {
		bg := context.Background()
		_, _ = client.DetachGroupPolicy(bg, &iam.DetachGroupPolicyInput{GroupName: group, PolicyArn: arn})
		_, _ = client.DeleteGroup(bg, &iam.DeleteGroupInput{GroupName: group})
		_, _ = client.DetachRolePolicy(bg, &iam.DetachRolePolicyInput{RoleName: role, PolicyArn: arn})
		_, _ = client.DeleteRole(bg, &iam.DeleteRoleInput{RoleName: role})
		_, _ = client.DetachUserPolicy(bg, &iam.DetachUserPolicyInput{UserName: user, PolicyArn: arn})

		for _, name := range []*string{user, bounded} {
			_, _ = client.DeleteUser(bg, &iam.DeleteUserInput{UserName: name})
		}
	})

	iamOK[*iam.CreateUserOutput](t)(client.CreateUser(ctx, &iam.CreateUserInput{UserName: user}))
	iamOK[*iam.CreateUserOutput](t)(client.CreateUser(ctx, &iam.CreateUserInput{UserName: bounded, PermissionsBoundary: arn}))
	iamOK[*iam.CreateRoleOutput](t)(client.CreateRole(ctx, &iam.CreateRoleInput{
		RoleName: role, Path: path, AssumeRolePolicyDocument: aws.String(iamTrustPolicy),
	}))
	iamOK[*iam.CreateGroupOutput](t)(client.CreateGroup(ctx, &iam.CreateGroupInput{GroupName: group}))
	iamOK[*iam.AttachUserPolicyOutput](t)(client.AttachUserPolicy(ctx, &iam.AttachUserPolicyInput{UserName: user, PolicyArn: arn}))
	iamOK[*iam.AttachRolePolicyOutput](t)(client.AttachRolePolicy(ctx, &iam.AttachRolePolicyInput{RoleName: role, PolicyArn: arn}))
	iamOK[*iam.AttachGroupPolicyOutput](t)(client.AttachGroupPolicy(ctx, &iam.AttachGroupPolicyInput{GroupName: group, PolicyArn: arn}))

	for name, in := range map[string]*iam.ListEntitiesForPolicyInput{
		"all":         {},
		"roles":       {EntityFilter: types.EntityTypeRole},
		"permissions": {PolicyUsageFilter: types.PolicyUsageTypePermissionsPolicy},
		"boundaries":  {PolicyUsageFilter: types.PolicyUsageTypePermissionsBoundary},
		"under_path":  {PathPrefix: path},
	} {
		in.PolicyArn = arn
		out := iamOK[*iam.ListEntitiesForPolicyOutput](t)(client.ListEntitiesForPolicy(ctx, in))
		golden.New(t, iamIgnore).Assert(t.Name()+"_"+name, out)
	}

	var (
		pages  []string
		marker *string
	)

	for range 5 {
		page := iamOK[*iam.ListEntitiesForPolicyOutput](t)(client.ListEntitiesForPolicy(ctx, &iam.ListEntitiesForPolicyInput{
			PolicyArn: arn, MaxItems: aws.Int32(1), Marker: marker,
		}))

		for _, g := range page.PolicyGroups {
			pages = append(pages, aws.ToString(g.GroupName))
		}

		for _, u := range page.PolicyUsers {
			pages = append(pages, aws.ToString(u.UserName))
		}

		for _, r := range page.PolicyRoles {
			pages = append(pages, aws.ToString(r.RoleName))
		}

		if marker = page.Marker; marker == nil {
			break
		}
	}

	if want := strings.Join([]string{*group, *role, *bounded, *user}, " "); strings.Join(pages, " ") != want {
		t.Errorf("entities page by page = %v, want %s", pages, want)
	}

	_, err := client.ListEntitiesForPolicy(ctx, &iam.ListEntitiesForPolicyInput{PolicyArn: aws.String(iamMissingArn)})
	refused.add(t, "missing_policy", err)
	_, err = client.ListEntitiesForPolicy(ctx, &iam.ListEntitiesForPolicyInput{PolicyArn: arn, EntityFilter: "Robot"})
	refused.add(t, "unknown_entity_filter", err)
	_, err = client.ListEntitiesForPolicy(ctx, &iam.ListEntitiesForPolicyInput{PolicyArn: arn, PolicyUsageFilter: "Anything"})
	refused.add(t, "unknown_usage_filter", err)
	golden.New(t).Assert(t.Name()+"_refused", refused)
}

// TestIAM_OpenIDConnectClientIDs adds and removes the audiences of a provider,
// both of which may be repeated.
func TestIAM_OpenIDConnectClientIDs(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()
	refused := iamRefusals{}

	created := iamOK[*iam.CreateOpenIDConnectProviderOutput](t)(client.CreateOpenIDConnectProvider(ctx, &iam.CreateOpenIDConnectProviderInput{
		Url: aws.String("https://client-ids.example.com"), ClientIDList: []string{"first"},
		ThumbprintList: []string{"6938fd4d98bab03faadb97b34396831e3780aea1"},
	}))
	arn := created.OpenIDConnectProviderArn

	t.Cleanup(func() {
		_, _ = client.DeleteOpenIDConnectProvider(context.Background(), &iam.DeleteOpenIDConnectProviderInput{OpenIDConnectProviderArn: arn})
	})

	add := func(provider *string, id string) error {
		_, err := client.AddClientIDToOpenIDConnectProvider(ctx, &iam.AddClientIDToOpenIDConnectProviderInput{
			OpenIDConnectProviderArn: provider, ClientID: aws.String(id),
		})

		return err
	}
	remove := func(provider *string, id string) error {
		_, err := client.RemoveClientIDFromOpenIDConnectProvider(ctx, &iam.RemoveClientIDFromOpenIDConnectProviderInput{
			OpenIDConnectProviderArn: provider, ClientID: aws.String(id),
		})

		return err
	}

	for _, err := range []error{add(arn, "second"), add(arn, "second"), add(arn, "third"), remove(arn, "first"), remove(arn, "first")} {
		if err != nil {
			t.Fatal(err)
		}
	}

	got := iamOK[*iam.GetOpenIDConnectProviderOutput](t)(client.GetOpenIDConnectProvider(ctx, &iam.GetOpenIDConnectProviderInput{
		OpenIDConnectProviderArn: arn,
	}))
	golden.New(t, iamIgnore, golden.WithIgnoreOrder(false)).Assert(t.Name()+"_get", got.ClientIDList)

	missing := aws.String("arn:aws:iam::000000000000:oidc-provider/" + iamMissing)
	refused.add(t, "add_to_missing_provider", add(missing, "x"))
	refused.add(t, "remove_from_missing_provider", remove(missing, "x"))
	refused.add(t, "long_client_id", add(arn, strings.Repeat("a", 256)))

	// A provider holds a hundred audiences, of which two are taken.
	for i := range 98 {
		if err := add(arn, "client-"+strings.Repeat("x", i+1)); err != nil {
			t.Fatal(err)
		}
	}

	refused.add(t, "client_id_over_quota", add(arn, "one-more"))
	golden.New(t).Assert(t.Name()+"_refused", refused)
}
