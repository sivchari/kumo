//go:build integration

package integration

import (
	"context"
	"net/url"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/iam"
	"github.com/aws/aws-sdk-go-v2/service/iam/types"
	"github.com/sivchari/golden"
)

// iamUserIgnore lists the dynamic fields of IAM user responses. Arn and Path
// are deterministic and stay in the goldens.
var iamUserIgnore = []string{
	"ResultMetadata", "UserId", "CreateDate", "PolicyId", "UpdateDate", "Marker", "AccessKeyId", "SecretAccessKey", "RoleId", "GroupId",
}

// iamStrongPassword satisfies the default account password policy.
const iamStrongPassword = "Iam-Usr-Passw0rd!"

// createIAMUserWithCleanup creates a user and, when the test ends, removes
// everything that would block its deletion before deleting it.
func createIAMUserWithCleanup(t *testing.T, client *iam.Client, name string) {
	t.Helper()

	if _, err := client.CreateUser(t.Context(), &iam.CreateUserInput{UserName: aws.String(name)}); err != nil {
		t.Fatalf("failed to create user %s: %v", name, err)
	}

	t.Cleanup(func() { deleteIAMUserCompletely(client, name) })
}

// deleteIAMUserCompletely deletes a user together with its policies, keys and
// login profile, ignoring every error.
func deleteIAMUserCompletely(client *iam.Client, name string) {
	ctx := context.Background()
	user := aws.String(name)

	_, _ = client.DeleteLoginProfile(ctx, &iam.DeleteLoginProfileInput{UserName: user})

	if keys, err := client.ListAccessKeys(ctx, &iam.ListAccessKeysInput{UserName: user}); err == nil {
		for _, k := range keys.AccessKeyMetadata {
			_, _ = client.DeleteAccessKey(ctx, &iam.DeleteAccessKeyInput{UserName: user, AccessKeyId: k.AccessKeyId})
		}
	}

	if inline, err := client.ListUserPolicies(ctx, &iam.ListUserPoliciesInput{UserName: user}); err == nil {
		for _, p := range inline.PolicyNames {
			_, _ = client.DeleteUserPolicy(ctx, &iam.DeleteUserPolicyInput{UserName: user, PolicyName: aws.String(p)})
		}
	}

	if attached, err := client.ListAttachedUserPolicies(ctx, &iam.ListAttachedUserPoliciesInput{UserName: user}); err == nil {
		for _, p := range attached.AttachedPolicies {
			_, _ = client.DetachUserPolicy(ctx, &iam.DetachUserPolicyInput{UserName: user, PolicyArn: p.PolicyArn})
		}
	}

	_, _ = client.DeleteUser(ctx, &iam.DeleteUserInput{UserName: user})
}

// assertIAMErrors runs every call, which must fail, and asserts the recorded
// errors against the golden of the test.
func assertIAMErrors(t *testing.T, cases map[string]func() error) {
	t.Helper()

	assertIAMErrorsAt(t, t.Name(), cases)
}

// assertIAMErrorsAt is assertIAMErrors with an explicit golden name, for tests
// that record error sets at more than one point.
func assertIAMErrorsAt(t *testing.T, goldenName string, cases map[string]func() error) {
	t.Helper()

	got := make(map[string]*iamError, len(cases))

	for name, call := range cases {
		err := call()
		if err == nil {
			t.Errorf("%s: expected an error", name)

			continue
		}

		got[name] = iamErrorOf(t, err)
	}

	golden.New(t).Assert(goldenName, got)
}

func TestIAM_UserInlinePolicies(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()
	ignore := golden.WithIgnoreFields(iamUserIgnore...)

	const userName = "iam-usr-inline-user"

	createIAMUserWithCleanup(t, client, userName)

	first := iamPolicyDocument("s3:GetObject")
	second := iamPolicyDocument("s3:PutObject")

	for _, p := range []struct{ name, doc string }{{"inline-a", first}, {"inline-a", second}, {"inline-b", first}} {
		if _, err := client.PutUserPolicy(ctx, &iam.PutUserPolicyInput{
			UserName: aws.String(userName), PolicyName: aws.String(p.name), PolicyDocument: aws.String(p.doc),
		}); err != nil {
			t.Fatalf("PutUserPolicy %s: %v", p.name, err)
		}
	}

	got, err := client.GetUserPolicy(ctx, &iam.GetUserPolicyInput{UserName: aws.String(userName), PolicyName: aws.String("inline-a")})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_get", got)

	// Putting a policy twice replaces it, and IAM reports the document URL-encoded.
	if doc, err := url.QueryUnescape(aws.ToString(got.PolicyDocument)); err != nil || doc != second {
		t.Errorf("PolicyDocument: got %q (err %v), want the replacement %q", doc, err, second)
	}

	list, err := client.ListUserPolicies(ctx, &iam.ListUserPoliciesInput{UserName: aws.String(userName)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_list", list)

	page, err := client.ListUserPolicies(ctx, &iam.ListUserPoliciesInput{UserName: aws.String(userName), MaxItems: aws.Int32(1)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_list_first_page", page)

	if !page.IsTruncated || aws.ToString(page.Marker) == "" {
		t.Fatalf("first page: want IsTruncated with a Marker, got truncated=%v marker=%q", page.IsTruncated, aws.ToString(page.Marker))
	}

	rest, err := client.ListUserPolicies(ctx, &iam.ListUserPoliciesInput{UserName: aws.String(userName), MaxItems: aws.Int32(1), Marker: page.Marker})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_list_second_page", rest)

	assertIAMErrors(t, map[string]func() error{
		"delete_user_with_inline_policies": func() error {
			_, err := client.DeleteUser(ctx, &iam.DeleteUserInput{UserName: aws.String(userName)})

			return err
		},
		"put_missing_user": func() error {
			_, err := client.PutUserPolicy(ctx, &iam.PutUserPolicyInput{
				UserName: aws.String("iam-usr-inline-missing"), PolicyName: aws.String("p"), PolicyDocument: aws.String(first),
			})

			return err
		},
		"put_malformed_document": func() error {
			_, err := client.PutUserPolicy(ctx, &iam.PutUserPolicyInput{
				UserName: aws.String(userName), PolicyName: aws.String("p"), PolicyDocument: aws.String("not json"),
			})

			return err
		},
		"put_invalid_policy_name": func() error {
			_, err := client.PutUserPolicy(ctx, &iam.PutUserPolicyInput{
				UserName: aws.String(userName), PolicyName: aws.String("bad name!"), PolicyDocument: aws.String(first),
			})

			return err
		},
		"get_missing_user": func() error {
			_, err := client.GetUserPolicy(ctx, &iam.GetUserPolicyInput{UserName: aws.String("iam-usr-inline-missing"), PolicyName: aws.String("inline-a")})

			return err
		},
		"get_missing_policy": func() error {
			_, err := client.GetUserPolicy(ctx, &iam.GetUserPolicyInput{UserName: aws.String(userName), PolicyName: aws.String("missing")})

			return err
		},
		"delete_missing_policy": func() error {
			_, err := client.DeleteUserPolicy(ctx, &iam.DeleteUserPolicyInput{UserName: aws.String(userName), PolicyName: aws.String("missing")})

			return err
		},
		"list_missing_user": func() error {
			_, err := client.ListUserPolicies(ctx, &iam.ListUserPoliciesInput{UserName: aws.String("iam-usr-inline-missing")})

			return err
		},
		"list_invalid_marker": func() error {
			_, err := client.ListUserPolicies(ctx, &iam.ListUserPoliciesInput{UserName: aws.String(userName), Marker: aws.String("not-a-marker")})

			return err
		},
	})

	for _, name := range []string{"inline-a", "inline-b"} {
		if _, err := client.DeleteUserPolicy(ctx, &iam.DeleteUserPolicyInput{UserName: aws.String(userName), PolicyName: aws.String(name)}); err != nil {
			t.Fatalf("DeleteUserPolicy %s: %v", name, err)
		}
	}

	empty, err := client.ListUserPolicies(ctx, &iam.ListUserPoliciesInput{UserName: aws.String(userName)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_list_after_delete", empty)
}

// TestIAM_UserInlinePolicyQuota covers the 2,048 character limit IAM puts on
// the inline policies of a user, which excludes white space.
func TestIAM_UserInlinePolicyQuota(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()

	const userName = "iam-usr-quota-user"

	createIAMUserWithCleanup(t, client, userName)

	padding := ""
	for range 1500 {
		padding += " \n"
	}

	if _, err := client.PutUserPolicy(ctx, &iam.PutUserPolicyInput{
		UserName: aws.String(userName), PolicyName: aws.String("padded"), PolicyDocument: aws.String(iamS3ReadPolicy + padding),
	}); err != nil {
		t.Fatalf("white space must not count against the quota: %v", err)
	}

	huge := `{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Action":"s3:GetObject","Resource":"arn:aws:s3:::`
	for range 2100 {
		huge += "a"
	}

	huge += `"}]}`

	assertIAMErrors(t, map[string]func() error{
		"over_quota": func() error {
			_, err := client.PutUserPolicy(ctx, &iam.PutUserPolicyInput{
				UserName: aws.String(userName), PolicyName: aws.String("huge"), PolicyDocument: aws.String(huge),
			})

			return err
		},
	})
}

func TestIAM_ListAttachedUserPolicies(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()
	ignore := golden.WithIgnoreFields(iamUserIgnore...)

	const userName = "iam-usr-attached-user"

	// The policies are created first so that they are deleted last, after the
	// user's cleanup has detached them.
	readArn := createIAMTestPolicy(t, client, "iam-usr-attached-read", iamPolicyDocument("s3:GetObject"))
	writeArn := createIAMTestPolicy(t, client, "iam-usr-attached-write", iamPolicyDocument("s3:PutObject"))

	createIAMUserWithCleanup(t, client, userName)

	for _, arn := range []string{writeArn, readArn} {
		if _, err := client.AttachUserPolicy(ctx, &iam.AttachUserPolicyInput{UserName: aws.String(userName), PolicyArn: aws.String(arn)}); err != nil {
			t.Fatal(err)
		}
	}

	list, err := client.ListAttachedUserPolicies(ctx, &iam.ListAttachedUserPoliciesInput{UserName: aws.String(userName)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_list", list)

	other, err := client.ListAttachedUserPolicies(ctx, &iam.ListAttachedUserPoliciesInput{
		UserName: aws.String(userName), PathPrefix: aws.String("/iam-usr-attached-other/"),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_list_other_prefix", other)

	page, err := client.ListAttachedUserPolicies(ctx, &iam.ListAttachedUserPoliciesInput{UserName: aws.String(userName), MaxItems: aws.Int32(1)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_list_first_page", page)

	if !page.IsTruncated || aws.ToString(page.Marker) == "" {
		t.Fatalf("first page: want IsTruncated with a Marker, got truncated=%v marker=%q", page.IsTruncated, aws.ToString(page.Marker))
	}

	if _, err := client.DetachUserPolicy(ctx, &iam.DetachUserPolicyInput{UserName: aws.String(userName), PolicyArn: aws.String(readArn)}); err != nil {
		t.Fatal(err)
	}

	after, err := client.ListAttachedUserPolicies(ctx, &iam.ListAttachedUserPoliciesInput{UserName: aws.String(userName)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_list_after_detach", after)

	assertIAMErrors(t, map[string]func() error{
		"missing_user": func() error {
			_, err := client.ListAttachedUserPolicies(ctx, &iam.ListAttachedUserPoliciesInput{UserName: aws.String("iam-usr-attached-missing")})

			return err
		},
		"invalid_path_prefix": func() error {
			_, err := client.ListAttachedUserPolicies(ctx, &iam.ListAttachedUserPoliciesInput{UserName: aws.String(userName), PathPrefix: aws.String("no-slash")})

			return err
		},
		"delete_user_with_attached_policy": func() error {
			_, err := client.DeleteUser(ctx, &iam.DeleteUserInput{UserName: aws.String(userName)})

			return err
		},
	})
}

func TestIAM_UserTags(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()
	ignore := golden.WithIgnoreFields(iamUserIgnore...)

	const userName = "iam-usr-tags-user"

	createIAMUserWithCleanup(t, client, userName)

	if _, err := client.TagUser(ctx, &iam.TagUserInput{
		UserName: aws.String(userName),
		Tags: []types.Tag{
			{Key: aws.String("Name"), Value: aws.String("first")},
			{Key: aws.String("Owner"), Value: aws.String("team-a")},
		},
	}); err != nil {
		t.Fatal(err)
	}

	// Tag keys are not distinguished by case: "name" overwrites "Name".
	if _, err := client.TagUser(ctx, &iam.TagUserInput{
		UserName: aws.String(userName),
		Tags: []types.Tag{
			{Key: aws.String("name"), Value: aws.String("second")},
			{Key: aws.String("Env"), Value: aws.String("dev")},
		},
	}); err != nil {
		t.Fatal(err)
	}

	list, err := client.ListUserTags(ctx, &iam.ListUserTagsInput{UserName: aws.String(userName)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_list", list)

	got, err := client.GetUser(ctx, &iam.GetUserInput{UserName: aws.String(userName)})
	if err != nil {
		t.Fatal(err)
	}

	if len(got.User.Tags) != len(list.Tags) {
		t.Errorf("GetUser reports %d tags, ListUserTags %d", len(got.User.Tags), len(list.Tags))
	}

	page, err := client.ListUserTags(ctx, &iam.ListUserTagsInput{UserName: aws.String(userName), MaxItems: aws.Int32(2)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_list_first_page", page)

	if !page.IsTruncated || aws.ToString(page.Marker) == "" {
		t.Fatalf("first page: want IsTruncated with a Marker, got truncated=%v marker=%q", page.IsTruncated, aws.ToString(page.Marker))
	}

	rest, err := client.ListUserTags(ctx, &iam.ListUserTagsInput{UserName: aws.String(userName), MaxItems: aws.Int32(2), Marker: page.Marker})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_list_second_page", rest)

	// Untagging is case-insensitive too, and a key that names no tag is ignored.
	if _, err := client.UntagUser(ctx, &iam.UntagUserInput{
		UserName: aws.String(userName), TagKeys: []string{"OWNER", "no-such-tag"},
	}); err != nil {
		t.Fatal(err)
	}

	after, err := client.ListUserTags(ctx, &iam.ListUserTagsInput{UserName: aws.String(userName)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_list_after_untag", after)

	assertIAMErrors(t, map[string]func() error{
		"tag_missing_user": func() error {
			_, err := client.TagUser(ctx, &iam.TagUserInput{
				UserName: aws.String("iam-usr-tags-missing"), Tags: []types.Tag{{Key: aws.String("a"), Value: aws.String("b")}},
			})

			return err
		},
		"tag_duplicate_keys": func() error {
			_, err := client.TagUser(ctx, &iam.TagUserInput{
				UserName: aws.String(userName),
				Tags:     []types.Tag{{Key: aws.String("Dup"), Value: aws.String("1")}, {Key: aws.String("dup"), Value: aws.String("2")}},
			})

			return err
		},
		"tag_invalid_key": func() error {
			_, err := client.TagUser(ctx, &iam.TagUserInput{
				UserName: aws.String(userName), Tags: []types.Tag{{Key: aws.String("bad#key"), Value: aws.String("b")}},
			})

			return err
		},
		"untag_missing_user": func() error {
			_, err := client.UntagUser(ctx, &iam.UntagUserInput{UserName: aws.String("iam-usr-tags-missing"), TagKeys: []string{"a"}})

			return err
		},
		"list_missing_user": func() error {
			_, err := client.ListUserTags(ctx, &iam.ListUserTagsInput{UserName: aws.String("iam-usr-tags-missing")})

			return err
		},
	})
}

func TestIAM_UserTagQuota(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()

	const userName = "iam-usr-tag-quota-user"

	createIAMUserWithCleanup(t, client, userName)

	tags := make([]types.Tag, 0, 50)
	for _, k := range []string{"a", "b", "c", "d", "e"} {
		for i := range 10 {
			tags = append(tags, types.Tag{Key: aws.String(k + string(rune('0'+i))), Value: aws.String("v")})
		}
	}

	if _, err := client.TagUser(ctx, &iam.TagUserInput{UserName: aws.String(userName), Tags: tags}); err != nil {
		t.Fatalf("tagging a user with 50 tags: %v", err)
	}

	assertIAMErrors(t, map[string]func() error{
		"fifty_first_tag": func() error {
			_, err := client.TagUser(ctx, &iam.TagUserInput{
				UserName: aws.String(userName), Tags: []types.Tag{{Key: aws.String("extra"), Value: aws.String("v")}},
			})

			return err
		},
	})
}

func TestIAM_RoleTags(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()
	ignore := golden.WithIgnoreFields(iamUserIgnore...)

	const roleName = "iam-role-tags-role"

	if _, err := client.CreateRole(ctx, &iam.CreateRoleInput{
		RoleName:                 aws.String(roleName),
		AssumeRolePolicyDocument: aws.String(`{"Version":"2012-10-17","Statement":[]}`),
		Tags: []types.Tag{
			{Key: aws.String("Name"), Value: aws.String("first")},
			{Key: aws.String("Owner"), Value: aws.String("team-a")},
			{Key: aws.String("Env"), Value: aws.String("dev")},
		},
	}); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteRole(context.Background(), &iam.DeleteRoleInput{RoleName: aws.String(roleName)})
	})

	list, err := client.ListRoleTags(ctx, &iam.ListRoleTagsInput{RoleName: aws.String(roleName)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_list", list)

	page, err := client.ListRoleTags(ctx, &iam.ListRoleTagsInput{RoleName: aws.String(roleName), MaxItems: aws.Int32(2)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_list_first_page", page)

	if !page.IsTruncated || aws.ToString(page.Marker) == "" {
		t.Fatalf("first page: want IsTruncated with a Marker, got truncated=%v marker=%q", page.IsTruncated, aws.ToString(page.Marker))
	}

	// TagRole matches keys without regard to case, like TagUser.
	if _, err := client.TagRole(ctx, &iam.TagRoleInput{
		RoleName: aws.String(roleName), Tags: []types.Tag{{Key: aws.String("name"), Value: aws.String("second")}},
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := client.UntagRole(ctx, &iam.UntagRoleInput{RoleName: aws.String(roleName), TagKeys: []string{"owner", "no-such-tag"}}); err != nil {
		t.Fatal(err)
	}

	after, err := client.ListRoleTags(ctx, &iam.ListRoleTagsInput{RoleName: aws.String(roleName)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_list_after_untag", after)

	assertIAMErrors(t, map[string]func() error{
		"untag_missing_role": func() error {
			_, err := client.UntagRole(ctx, &iam.UntagRoleInput{RoleName: aws.String("iam-role-tags-missing"), TagKeys: []string{"a"}})

			return err
		},
		"list_missing_role": func() error {
			_, err := client.ListRoleTags(ctx, &iam.ListRoleTagsInput{RoleName: aws.String("iam-role-tags-missing")})

			return err
		},
		"tag_duplicate_keys": func() error {
			_, err := client.TagRole(ctx, &iam.TagRoleInput{
				RoleName: aws.String(roleName),
				Tags:     []types.Tag{{Key: aws.String("Dup"), Value: aws.String("1")}, {Key: aws.String("dup"), Value: aws.String("2")}},
			})

			return err
		},
	})
}

func TestIAM_LoginProfile(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()
	ignore := golden.WithIgnoreFields(iamUserIgnore...)

	const userName = "iam-usr-login-user"

	createIAMUserWithCleanup(t, client, userName)

	created, err := client.CreateLoginProfile(ctx, &iam.CreateLoginProfileInput{
		UserName: aws.String(userName), Password: aws.String(iamStrongPassword), PasswordResetRequired: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_create", created)

	got, err := client.GetLoginProfile(ctx, &iam.GetLoginProfileInput{UserName: aws.String(userName)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_get", got)

	if _, err := client.UpdateLoginProfile(ctx, &iam.UpdateLoginProfileInput{
		UserName:              aws.String(userName),
		Password:              aws.String("Another-Passw0rd!"),
		PasswordResetRequired: aws.Bool(false),
	}); err != nil {
		t.Fatal(err)
	}

	updated, err := client.GetLoginProfile(ctx, &iam.GetLoginProfileInput{UserName: aws.String(userName)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_get_updated", updated)

	assertIAMErrors(t, map[string]func() error{
		"create_duplicate": func() error {
			_, err := client.CreateLoginProfile(ctx, &iam.CreateLoginProfileInput{
				UserName: aws.String(userName), Password: aws.String(iamStrongPassword),
			})

			return err
		},
		"delete_user_with_login_profile": func() error {
			_, err := client.DeleteUser(ctx, &iam.DeleteUserInput{UserName: aws.String(userName)})

			return err
		},
		"update_weak_password": func() error {
			_, err := client.UpdateLoginProfile(ctx, &iam.UpdateLoginProfileInput{UserName: aws.String(userName), Password: aws.String("weak")})

			return err
		},
		"create_missing_user": func() error {
			_, err := client.CreateLoginProfile(ctx, &iam.CreateLoginProfileInput{
				UserName: aws.String("iam-usr-login-missing"), Password: aws.String(iamStrongPassword),
			})

			return err
		},
		"get_missing_user": func() error {
			_, err := client.GetLoginProfile(ctx, &iam.GetLoginProfileInput{UserName: aws.String("iam-usr-login-missing")})

			return err
		},
	})

	if _, err := client.DeleteLoginProfile(ctx, &iam.DeleteLoginProfileInput{UserName: aws.String(userName)}); err != nil {
		t.Fatal(err)
	}

	assertIAMErrorsAt(t, t.Name()+"_after_delete", map[string]func() error{
		"get": func() error {
			_, err := client.GetLoginProfile(ctx, &iam.GetLoginProfileInput{UserName: aws.String(userName)})

			return err
		},
		"update": func() error {
			_, err := client.UpdateLoginProfile(ctx, &iam.UpdateLoginProfileInput{UserName: aws.String(userName), PasswordResetRequired: aws.Bool(true)})

			return err
		},
		"delete": func() error {
			_, err := client.DeleteLoginProfile(ctx, &iam.DeleteLoginProfileInput{UserName: aws.String(userName)})

			return err
		},
		"create_weak_password": func() error {
			_, err := client.CreateLoginProfile(ctx, &iam.CreateLoginProfileInput{UserName: aws.String(userName), Password: aws.String("password")})

			return err
		},
	})
}

func TestIAM_UpdateUser(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()
	ignore := golden.WithIgnoreFields(iamUserIgnore...)

	const (
		oldName   = "iam-usr-update-old"
		newName   = "iam-usr-update-new"
		otherName = "iam-usr-update-other"
		groupName = "iam-usr-update-group"
	)

	// The policy is created first so that it is deleted last, after the user's
	// cleanup has detached it.
	policyArn := createIAMTestPolicy(t, client, "iam-usr-update-policy", iamPolicyDocument("s3:GetObject"))

	createIAMUserWithCleanup(t, client, otherName)
	// The renamed user is cleaned up under its new name; the old name only
	// matters when the test fails before the rename.
	createIAMUserWithCleanup(t, client, oldName)
	t.Cleanup(func() { deleteIAMUserCompletely(client, newName) })

	createIAMTestGroup(t, client, groupName, "")

	if _, err := client.AddUserToGroup(ctx, &iam.AddUserToGroupInput{GroupName: aws.String(groupName), UserName: aws.String(oldName)}); err != nil {
		t.Fatal(err)
	}

	if _, err := client.AttachUserPolicy(ctx, &iam.AttachUserPolicyInput{UserName: aws.String(oldName), PolicyArn: aws.String(policyArn)}); err != nil {
		t.Fatal(err)
	}

	if _, err := client.PutUserPolicy(ctx, &iam.PutUserPolicyInput{
		UserName: aws.String(oldName), PolicyName: aws.String("inline"), PolicyDocument: aws.String(iamS3ReadPolicy),
	}); err != nil {
		t.Fatal(err)
	}

	key, err := client.CreateAccessKey(ctx, &iam.CreateAccessKeyInput{UserName: aws.String(oldName)})
	if err != nil {
		t.Fatal(err)
	}

	assertIAMErrors(t, map[string]func() error{
		"rename_missing_user": func() error {
			_, err := client.UpdateUser(ctx, &iam.UpdateUserInput{UserName: aws.String("iam-usr-update-missing"), NewUserName: aws.String("whatever")})

			return err
		},
		"rename_onto_existing_user": func() error {
			_, err := client.UpdateUser(ctx, &iam.UpdateUserInput{UserName: aws.String(oldName), NewUserName: aws.String(otherName)})

			return err
		},
		"invalid_new_name": func() error {
			_, err := client.UpdateUser(ctx, &iam.UpdateUserInput{UserName: aws.String(oldName), NewUserName: aws.String("bad name!")})

			return err
		},
		"invalid_new_path": func() error {
			_, err := client.UpdateUser(ctx, &iam.UpdateUserInput{UserName: aws.String(oldName), NewPath: aws.String("no-slashes")})

			return err
		},
	})

	if _, err := client.UpdateUser(ctx, &iam.UpdateUserInput{
		UserName: aws.String(oldName), NewUserName: aws.String(newName), NewPath: aws.String("/iam-usr-update/"),
	}); err != nil {
		t.Fatal(err)
	}

	got, err := client.GetUser(ctx, &iam.GetUserInput{UserName: aws.String(newName)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_get", got)

	if _, err := client.GetUser(ctx, &iam.GetUserInput{UserName: aws.String(oldName)}); err == nil {
		t.Error("the old user name still resolves")
	}

	// Everything that referred to the user by name follows the rename.
	groups, err := client.ListGroupsForUser(ctx, &iam.ListGroupsForUserInput{UserName: aws.String(newName)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_groups", groups)

	members, err := client.GetGroup(ctx, &iam.GetGroupInput{GroupName: aws.String(groupName)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_group_members", members)

	attached, err := client.ListAttachedUserPolicies(ctx, &iam.ListAttachedUserPoliciesInput{UserName: aws.String(newName)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_attached", attached)

	inline, err := client.ListUserPolicies(ctx, &iam.ListUserPoliciesInput{UserName: aws.String(newName)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_inline", inline)

	keys, err := client.ListAccessKeys(ctx, &iam.ListAccessKeysInput{UserName: aws.String(newName)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_keys", keys)

	if len(keys.AccessKeyMetadata) != 1 || aws.ToString(keys.AccessKeyMetadata[0].AccessKeyId) != aws.ToString(key.AccessKey.AccessKeyId) {
		t.Errorf("the access key did not follow the rename: %v", keys.AccessKeyMetadata)
	}

	// A call that changes nothing succeeds.
	if _, err := client.UpdateUser(ctx, &iam.UpdateUserInput{UserName: aws.String(newName)}); err != nil {
		t.Fatalf("UpdateUser without changes: %v", err)
	}
}

func TestIAM_AccessKeyStatus(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()
	ignore := golden.WithIgnoreFields(iamUserIgnore...)

	const (
		userName  = "iam-usr-key-user"
		otherName = "iam-usr-key-other"
	)

	createIAMUserWithCleanup(t, client, userName)
	createIAMUserWithCleanup(t, client, otherName)

	key, err := client.CreateAccessKey(ctx, &iam.CreateAccessKeyInput{UserName: aws.String(userName)})
	if err != nil {
		t.Fatal(err)
	}

	keyID := key.AccessKey.AccessKeyId

	lastUsed, err := client.GetAccessKeyLastUsed(ctx, &iam.GetAccessKeyLastUsedInput{AccessKeyId: keyID})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_last_used", lastUsed)

	if _, err := client.UpdateAccessKey(ctx, &iam.UpdateAccessKeyInput{
		UserName: aws.String(userName), AccessKeyId: keyID, Status: types.StatusTypeInactive,
	}); err != nil {
		t.Fatal(err)
	}

	inactive, err := client.ListAccessKeys(ctx, &iam.ListAccessKeysInput{UserName: aws.String(userName)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_list_inactive", inactive)

	// Without UserName IAM acts on the owner of the key.
	if _, err := client.UpdateAccessKey(ctx, &iam.UpdateAccessKeyInput{AccessKeyId: keyID, Status: types.StatusTypeActive}); err != nil {
		t.Fatal(err)
	}

	active, err := client.ListAccessKeys(ctx, &iam.ListAccessKeysInput{UserName: aws.String(userName)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_list_active", active)

	// The error names the generated key, so it is checked outside the golden.
	_, err = client.UpdateAccessKey(ctx, &iam.UpdateAccessKeyInput{
		UserName: aws.String(otherName), AccessKeyId: keyID, Status: types.StatusTypeInactive,
	})
	if err == nil {
		t.Fatal("expected NoSuchEntity for a key that belongs to another user")
	}

	if got := iamErrorOf(t, err); got.Code != "NoSuchEntity" || got.HTTPStatus != 404 {
		t.Errorf("key of another user: got %s (%d), want NoSuchEntity (404)", got.Code, got.HTTPStatus)
	}

	assertIAMErrors(t, map[string]func() error{
		"update_missing_user": func() error {
			_, err := client.UpdateAccessKey(ctx, &iam.UpdateAccessKeyInput{
				UserName: aws.String("iam-usr-key-missing"), AccessKeyId: keyID, Status: types.StatusTypeInactive,
			})

			return err
		},
		"update_unknown_key": func() error {
			_, err := client.UpdateAccessKey(ctx, &iam.UpdateAccessKeyInput{
				UserName: aws.String(userName), AccessKeyId: aws.String("AKIAUNKNOWNKEY000000"), Status: types.StatusTypeInactive,
			})

			return err
		},
		"update_status_expired": func() error {
			_, err := client.UpdateAccessKey(ctx, &iam.UpdateAccessKeyInput{
				UserName: aws.String(userName), AccessKeyId: keyID, Status: types.StatusTypeExpired,
			})

			return err
		},
		"update_short_key_id": func() error {
			_, err := client.UpdateAccessKey(ctx, &iam.UpdateAccessKeyInput{
				UserName: aws.String(userName), AccessKeyId: aws.String("short"), Status: types.StatusTypeInactive,
			})

			return err
		},
		"last_used_unknown_key": func() error {
			_, err := client.GetAccessKeyLastUsed(ctx, &iam.GetAccessKeyLastUsedInput{AccessKeyId: aws.String("AKIAUNKNOWNKEY000000")})

			return err
		},
	})
}
