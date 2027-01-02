//go:build integration

package integration

import (
	"context"
	"slices"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/iam"
	"github.com/aws/aws-sdk-go-v2/service/iam/types"
)

// iamListPath holds what TestIAM_Lists lists by PathPrefix.
const iamListPath = "/iam-list/"

// iamListFunc reads one page of a list as the names of its items.
type iamListFunc func(limit *int32, marker *string) ([]string, *string, bool, error)

func iamPage[T any](items []T, name func(T) *string, marker *string, truncated bool) ([]string, *string, bool, error) {
	names := make([]string, 0, len(items))
	for _, item := range items {
		names = append(names, aws.ToString(name(item)))
	}

	return names, marker, truncated, nil
}

func iamString(s string) *string { return &s }

// createIAMListResources creates three of everything the lists return, against
// the order they are listed in, and returns the IDs of the access keys.
func createIAMListResources(t *testing.T, client *iam.Client) (keys []string) {
	t.Helper()

	ctx := t.Context()
	path := aws.String(iamListPath)
	a := aws.String("iam-list-a")
	names := []string{"iam-list-c", "iam-list-b", "iam-list-a"}

	// One of each outside the path, which a PathPrefix must leave out.
	outside := aws.String("iam-list-outside")
	createIAMTestUser(t, client, *outside)
	createIAMTestPolicy(t, client, *outside, "/")
	iamOK[*iam.CreateRoleOutput](t)(client.CreateRole(ctx, &iam.CreateRoleInput{RoleName: outside, AssumeRolePolicyDocument: aws.String(iamTrustPolicy)}))
	iamOK[*iam.CreateGroupOutput](t)(client.CreateGroup(ctx, &iam.CreateGroupInput{GroupName: outside}))
	iamOK[*iam.CreateInstanceProfileOutput](t)(client.CreateInstanceProfile(ctx, &iam.CreateInstanceProfileInput{InstanceProfileName: outside}))
	t.Cleanup(func() {
		bg := context.Background()
		_, _ = client.DeleteRole(bg, &iam.DeleteRoleInput{RoleName: outside})
		_, _ = client.DeleteGroup(bg, &iam.DeleteGroupInput{GroupName: outside})
		_, _ = client.DeleteInstanceProfile(bg, &iam.DeleteInstanceProfileInput{InstanceProfileName: outside})
	})

	arns := map[string]*string{}

	for _, name := range names {
		arns[name] = aws.String(createIAMTestPolicy(t, client, name, iamListPath))
		iamOK[*iam.CreateUserOutput](t)(client.CreateUser(ctx, &iam.CreateUserInput{UserName: &name, Path: path}))
		iamOK[*iam.CreateRoleOutput](t)(client.CreateRole(ctx, &iam.CreateRoleInput{RoleName: &name, Path: path, AssumeRolePolicyDocument: aws.String(iamTrustPolicy)}))
		iamOK[*iam.CreateGroupOutput](t)(client.CreateGroup(ctx, &iam.CreateGroupInput{GroupName: &name, Path: path}))
		iamOK[*iam.CreateInstanceProfileOutput](t)(client.CreateInstanceProfile(ctx, &iam.CreateInstanceProfileInput{InstanceProfileName: &name, Path: path}))
	}

	t.Cleanup(func() { deleteIAMListResources(client, names, arns) })

	for _, name := range names {
		tags := []types.Tag{{Key: &name, Value: &name}}
		doc := aws.String(iamS3ReadPolicy)

		iamOK[*iam.AddRoleToInstanceProfileOutput](t)(client.AddRoleToInstanceProfile(ctx, &iam.AddRoleToInstanceProfileInput{InstanceProfileName: &name, RoleName: a}))
		iamOK[*iam.AddUserToGroupOutput](t)(client.AddUserToGroup(ctx, &iam.AddUserToGroupInput{GroupName: &name, UserName: a}))

		if name != *a {
			iamOK[*iam.AddUserToGroupOutput](t)(client.AddUserToGroup(ctx, &iam.AddUserToGroupInput{GroupName: a, UserName: &name}))
		}

		iamOK[*iam.PutUserPolicyOutput](t)(client.PutUserPolicy(ctx, &iam.PutUserPolicyInput{UserName: a, PolicyName: &name, PolicyDocument: doc}))
		iamOK[*iam.PutRolePolicyOutput](t)(client.PutRolePolicy(ctx, &iam.PutRolePolicyInput{RoleName: a, PolicyName: &name, PolicyDocument: doc}))
		iamOK[*iam.PutGroupPolicyOutput](t)(client.PutGroupPolicy(ctx, &iam.PutGroupPolicyInput{GroupName: a, PolicyName: &name, PolicyDocument: doc}))
		iamOK[*iam.AttachUserPolicyOutput](t)(client.AttachUserPolicy(ctx, &iam.AttachUserPolicyInput{UserName: a, PolicyArn: arns[name]}))
		iamOK[*iam.AttachRolePolicyOutput](t)(client.AttachRolePolicy(ctx, &iam.AttachRolePolicyInput{RoleName: a, PolicyArn: arns[name]}))
		iamOK[*iam.AttachGroupPolicyOutput](t)(client.AttachGroupPolicy(ctx, &iam.AttachGroupPolicyInput{GroupName: a, PolicyArn: arns[name]}))
		iamOK[*iam.TagUserOutput](t)(client.TagUser(ctx, &iam.TagUserInput{UserName: a, Tags: tags}))
		iamOK[*iam.TagRoleOutput](t)(client.TagRole(ctx, &iam.TagRoleInput{RoleName: a, Tags: tags}))
	}

	for range 2 {
		out := iamOK[*iam.CreateAccessKeyOutput](t)(client.CreateAccessKey(ctx, &iam.CreateAccessKeyInput{UserName: a}))
		keys = append(keys, aws.ToString(out.AccessKey.AccessKeyId))
		iamOK[*iam.CreatePolicyVersionOutput](t)(client.CreatePolicyVersion(ctx, &iam.CreatePolicyVersionInput{PolicyArn: arns[*a], PolicyDocument: aws.String(iamS3ReadPolicy)}))
	}

	slices.Sort(keys)

	return keys
}

// deleteIAMListResources removes what createIAMListResources made, ignoring
// every error. The users and policies go with their own cleanups afterwards.
func deleteIAMListResources(client *iam.Client, names []string, arns map[string]*string) {
	ctx := context.Background()
	a := aws.String("iam-list-a")

	for _, name := range names {
		_, _ = client.RemoveRoleFromInstanceProfile(ctx, &iam.RemoveRoleFromInstanceProfileInput{InstanceProfileName: &name, RoleName: a})
		_, _ = client.DeleteRolePolicy(ctx, &iam.DeleteRolePolicyInput{RoleName: a, PolicyName: &name})
		_, _ = client.DeleteGroupPolicy(ctx, &iam.DeleteGroupPolicyInput{GroupName: a, PolicyName: &name})
		_, _ = client.DetachRolePolicy(ctx, &iam.DetachRolePolicyInput{RoleName: a, PolicyArn: arns[name]})
		_, _ = client.DetachGroupPolicy(ctx, &iam.DetachGroupPolicyInput{GroupName: a, PolicyArn: arns[name]})
		_, _ = client.RemoveUserFromGroup(ctx, &iam.RemoveUserFromGroupInput{GroupName: a, UserName: &name})
	}

	// Every user leaves its groups before the groups are deleted.
	for _, name := range names {
		deleteIAMUserCompletely(client, name)
	}

	for _, name := range names {
		_, _ = client.DeleteRole(ctx, &iam.DeleteRoleInput{RoleName: &name})
		_, _ = client.DeleteGroup(ctx, &iam.DeleteGroupInput{GroupName: &name})
		_, _ = client.DeleteInstanceProfile(ctx, &iam.DeleteInstanceProfileInput{InstanceProfileName: &name})
	}
}

// iamLists returns every paginated list of IAM, read for the parent named
// parent.
func iamLists(t *testing.T, client *iam.Client, parent, policyArn *string) map[string]iamListFunc {
	ctx := context.WithoutCancel(t.Context())
	path := aws.String(iamListPath)
	policyName := func(p types.AttachedPolicy) *string { return p.PolicyName }
	groupName := func(g types.Group) *string { return g.GroupName }
	userName := func(u types.User) *string { return u.UserName }
	profileName := func(p types.InstanceProfile) *string { return p.InstanceProfileName }
	tagName := func(tag types.Tag) *string { return tag.Key }

	return map[string]iamListFunc{
		"ListUsers": func(n *int32, m *string) ([]string, *string, bool, error) {
			out, err := client.ListUsers(ctx, &iam.ListUsersInput{PathPrefix: path, MaxItems: n, Marker: m})
			if err != nil {
				return nil, nil, false, err
			}

			return iamPage(out.Users, userName, out.Marker, out.IsTruncated)
		},
		"ListRoles": func(n *int32, m *string) ([]string, *string, bool, error) {
			out, err := client.ListRoles(ctx, &iam.ListRolesInput{PathPrefix: path, MaxItems: n, Marker: m})
			if err != nil {
				return nil, nil, false, err
			}

			return iamPage(out.Roles, func(r types.Role) *string { return r.RoleName }, out.Marker, out.IsTruncated)
		},
		"ListPolicies": func(n *int32, m *string) ([]string, *string, bool, error) {
			out, err := client.ListPolicies(ctx, &iam.ListPoliciesInput{PathPrefix: path, MaxItems: n, Marker: m})
			if err != nil {
				return nil, nil, false, err
			}

			return iamPage(out.Policies, func(p types.Policy) *string { return p.PolicyName }, out.Marker, out.IsTruncated)
		},
		"ListGroups": func(n *int32, m *string) ([]string, *string, bool, error) {
			out, err := client.ListGroups(ctx, &iam.ListGroupsInput{PathPrefix: path, MaxItems: n, Marker: m})
			if err != nil {
				return nil, nil, false, err
			}

			return iamPage(out.Groups, groupName, out.Marker, out.IsTruncated)
		},
		"ListInstanceProfiles": func(n *int32, m *string) ([]string, *string, bool, error) {
			out, err := client.ListInstanceProfiles(ctx, &iam.ListInstanceProfilesInput{PathPrefix: path, MaxItems: n, Marker: m})
			if err != nil {
				return nil, nil, false, err
			}

			return iamPage(out.InstanceProfiles, profileName, out.Marker, out.IsTruncated)
		},
		"ListInstanceProfilesForRole": func(n *int32, m *string) ([]string, *string, bool, error) {
			out, err := client.ListInstanceProfilesForRole(ctx, &iam.ListInstanceProfilesForRoleInput{RoleName: parent, MaxItems: n, Marker: m})
			if err != nil {
				return nil, nil, false, err
			}

			return iamPage(out.InstanceProfiles, profileName, out.Marker, out.IsTruncated)
		},
		"GetGroup": func(n *int32, m *string) ([]string, *string, bool, error) {
			out, err := client.GetGroup(ctx, &iam.GetGroupInput{GroupName: parent, MaxItems: n, Marker: m})
			if err != nil {
				return nil, nil, false, err
			}

			return iamPage(out.Users, userName, out.Marker, out.IsTruncated)
		},
		"ListGroupsForUser": func(n *int32, m *string) ([]string, *string, bool, error) {
			out, err := client.ListGroupsForUser(ctx, &iam.ListGroupsForUserInput{UserName: parent, MaxItems: n, Marker: m})
			if err != nil {
				return nil, nil, false, err
			}

			return iamPage(out.Groups, groupName, out.Marker, out.IsTruncated)
		},
		"ListUserPolicies": func(n *int32, m *string) ([]string, *string, bool, error) {
			out, err := client.ListUserPolicies(ctx, &iam.ListUserPoliciesInput{UserName: parent, MaxItems: n, Marker: m})
			if err != nil {
				return nil, nil, false, err
			}

			return iamPage(out.PolicyNames, iamString, out.Marker, out.IsTruncated)
		},
		"ListRolePolicies": func(n *int32, m *string) ([]string, *string, bool, error) {
			out, err := client.ListRolePolicies(ctx, &iam.ListRolePoliciesInput{RoleName: parent, MaxItems: n, Marker: m})
			if err != nil {
				return nil, nil, false, err
			}

			return iamPage(out.PolicyNames, iamString, out.Marker, out.IsTruncated)
		},
		"ListGroupPolicies": func(n *int32, m *string) ([]string, *string, bool, error) {
			out, err := client.ListGroupPolicies(ctx, &iam.ListGroupPoliciesInput{GroupName: parent, MaxItems: n, Marker: m})
			if err != nil {
				return nil, nil, false, err
			}

			return iamPage(out.PolicyNames, iamString, out.Marker, out.IsTruncated)
		},
		"ListAttachedUserPolicies": func(n *int32, m *string) ([]string, *string, bool, error) {
			out, err := client.ListAttachedUserPolicies(ctx, &iam.ListAttachedUserPoliciesInput{UserName: parent, MaxItems: n, Marker: m})
			if err != nil {
				return nil, nil, false, err
			}

			return iamPage(out.AttachedPolicies, policyName, out.Marker, out.IsTruncated)
		},
		"ListAttachedRolePolicies": func(n *int32, m *string) ([]string, *string, bool, error) {
			out, err := client.ListAttachedRolePolicies(ctx, &iam.ListAttachedRolePoliciesInput{RoleName: parent, MaxItems: n, Marker: m})
			if err != nil {
				return nil, nil, false, err
			}

			return iamPage(out.AttachedPolicies, policyName, out.Marker, out.IsTruncated)
		},
		"ListAttachedGroupPolicies": func(n *int32, m *string) ([]string, *string, bool, error) {
			out, err := client.ListAttachedGroupPolicies(ctx, &iam.ListAttachedGroupPoliciesInput{GroupName: parent, MaxItems: n, Marker: m})
			if err != nil {
				return nil, nil, false, err
			}

			return iamPage(out.AttachedPolicies, policyName, out.Marker, out.IsTruncated)
		},
		"ListUserTags": func(n *int32, m *string) ([]string, *string, bool, error) {
			out, err := client.ListUserTags(ctx, &iam.ListUserTagsInput{UserName: parent, MaxItems: n, Marker: m})
			if err != nil {
				return nil, nil, false, err
			}

			return iamPage(out.Tags, tagName, out.Marker, out.IsTruncated)
		},
		"ListRoleTags": func(n *int32, m *string) ([]string, *string, bool, error) {
			out, err := client.ListRoleTags(ctx, &iam.ListRoleTagsInput{RoleName: parent, MaxItems: n, Marker: m})
			if err != nil {
				return nil, nil, false, err
			}

			return iamPage(out.Tags, tagName, out.Marker, out.IsTruncated)
		},
		"ListAccessKeys": func(n *int32, m *string) ([]string, *string, bool, error) {
			out, err := client.ListAccessKeys(ctx, &iam.ListAccessKeysInput{UserName: parent, MaxItems: n, Marker: m})
			if err != nil {
				return nil, nil, false, err
			}

			return iamPage(out.AccessKeyMetadata, func(k types.AccessKeyMetadata) *string { return k.AccessKeyId }, out.Marker, out.IsTruncated)
		},
		"ListPolicyVersions": func(n *int32, m *string) ([]string, *string, bool, error) {
			out, err := client.ListPolicyVersions(ctx, &iam.ListPolicyVersionsInput{PolicyArn: policyArn, MaxItems: n, Marker: m})
			if err != nil {
				return nil, nil, false, err
			}

			return iamPage(out.Versions, func(v types.PolicyVersion) *string { return v.VersionId }, out.Marker, out.IsTruncated)
		},
	}
}

// requireIAMPages reads a list whole, in a page of exactly its size, and in two
// pages, and returns the marker between the two.
func requireIAMPages(t *testing.T, list iamListFunc, want []string) *string {
	t.Helper()

	size := int32(len(want))

	for _, limit := range []*int32{nil, &size} {
		got, marker, more, err := list(limit, nil)
		if err != nil || !slices.Equal(got, want) || more || marker != nil {
			t.Fatalf("whole list = %v, truncated=%v, %v, want %v", got, more, err, want)
		}
	}

	size--

	first, marker, more, err := list(&size, nil)
	if err != nil || !slices.Equal(first, want[:size]) || !more || marker == nil {
		t.Fatalf("first page = %v, truncated=%v, %v, want %v", first, more, err, want[:size])
	}

	rest, last, more, err := list(&size, marker)
	if err != nil || !slices.Equal(rest, want[size:]) || more || last != nil {
		t.Fatalf("second page = %v, truncated=%v, %v, want %v", rest, more, err, want[size:])
	}

	return marker
}

// TestIAM_Lists pages every list of IAM. What the lists share is checked once.
func TestIAM_Lists(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()
	keys := createIAMListResources(t, client)
	a, b := aws.String("iam-list-a"), aws.String("iam-list-b")
	arn := aws.String("arn:aws:iam::000000000000:policy/iam-list/iam-list-a")
	named := []string{"iam-list-a", "iam-list-b", "iam-list-c"}
	lists := iamLists(t, client, a, arn)
	markers := map[string]*string{}

	for operation, list := range lists {
		want := named

		switch operation {
		case "ListAccessKeys":
			want = keys
		case "ListPolicyVersions":
			want = []string{"v3", "v2", "v1"}
		}

		t.Run(operation, func(t *testing.T) {
			markers[operation] = requireIAMPages(t, list, want)
		})
	}

	invalid := func(name string, list iamListFunc, limit *int32, marker *string) {
		t.Helper()

		_, _, _, err := list(limit, marker)
		if err == nil || iamErrorOf(t, err).Code != "ValidationError" {
			t.Errorf("%s: got %v, want ValidationError", name, err)
		}
	}

	// A marker belongs to the list, and the parent, that issued it.
	invalid("marker of another list", lists["ListRoles"], nil, markers["ListUsers"])
	invalid("garbage marker", lists["ListUsers"], nil, aws.String("not-a-marker"))
	invalid("marker that is not base64", lists["ListUsers"], nil, aws.String("%%%"))
	invalid("marker of another user", iamLists(t, client, b, arn)["ListUserPolicies"], nil, markers["ListUserPolicies"])
	invalid("marker of another group", iamLists(t, client, b, arn)["GetGroup"], nil, markers["GetGroup"])
	invalid("MaxItems 0", lists["ListUsers"], aws.Int32(0), nil)
	invalid("MaxItems 1001", lists["ListUsers"], aws.Int32(1001), nil)

	// A bad MaxItems is reported before the parent is looked up.
	missing := iamLists(t, client, aws.String(iamMissing), aws.String(iamMissingArn))
	for _, operation := range []string{"ListRolePolicies", "ListAttachedRolePolicies", "ListInstanceProfilesForRole", "ListAccessKeys"} {
		invalid(operation+" of a missing parent", missing[operation], aws.Int32(1001), nil)
	}

	// A page resumes after the item it ended with, even if that item is gone.
	two := aws.Int32(2)
	first := iamOK[*iam.ListRolePoliciesOutput](t)(client.ListRolePolicies(ctx, &iam.ListRolePoliciesInput{RoleName: a, MaxItems: two}))
	iamOK[*iam.DeleteRolePolicyOutput](t)(client.DeleteRolePolicy(ctx, &iam.DeleteRolePolicyInput{RoleName: a, PolicyName: b}))
	rest := iamOK[*iam.ListRolePoliciesOutput](t)(client.ListRolePolicies(ctx, &iam.ListRolePoliciesInput{RoleName: a, MaxItems: two, Marker: first.Marker}))

	if want := []string{"iam-list-c"}; !slices.Equal(rest.PolicyNames, want) {
		t.Errorf("page after the deletion = %v, want %v", rest.PolicyNames, want)
	}
}
