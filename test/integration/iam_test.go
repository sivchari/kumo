//go:build integration

package integration

import (
	"context"
	"errors"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/iam"
	"github.com/aws/aws-sdk-go-v2/service/iam/types"
	"github.com/aws/smithy-go"
	"github.com/sivchari/golden"
)

// iamIgnore leaves out what differs from run to run. ARNs, paths and names do
// not, so they stay in the goldens.
var iamIgnore = golden.WithIgnoreFields(
	"ResultMetadata", "UserId", "RoleId", "GroupId", "PolicyId", "InstanceProfileId",
	"AccessKeyId", "SecretAccessKey", "CreateDate", "UpdateDate",
)

const (
	iamS3ReadPolicy = `{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Action":"s3:GetObject","Resource":"*"}]}`
	// iamTrustPolicy holds spaces and a plus sign, so that goldens show how
	// they are encoded.
	iamTrustPolicy = `{"Version": "2012-10-17", "Statement": [{"Effect": "Allow", "Principal": {"Service": "ec2.amazonaws.com"}, "Action": "sts:AssumeRole", "Condition": {"StringEquals": {"sts:ExternalId": "a+b/c"}}}]}`
	// iamSpacedPolicy is an identity policy with what iamTrustPolicy has to
	// encode.
	iamSpacedPolicy = `{"Version": "2012-10-17", "Statement": [{"Effect": "Allow", "Action": "s3:GetObject", "Resource": "arn:aws:s3:::a+b/c"}]}`
	// iamStrongPassword satisfies the default account password policy.
	iamStrongPassword = "Iam-Usr-Passw0rd!"
	iamMissing        = "iam-missing"
	iamMissingArn     = "arn:aws:iam::000000000000:policy/iam-missing"
)

func newIAMClient(t *testing.T) *iam.Client {
	t.Helper()

	return iam.NewFromConfig(awsConfig(t), func(o *iam.Options) {
		o.BaseEndpoint = aws.String(testEndpoint())
	})
}

// iamError is the error code, HTTP status and message of a failed IAM call,
// recorded in goldens.
type iamError struct {
	Code       string
	HTTPStatus int
	Message    string
}

// iamErrorOf returns the details of err, which must be an IAM API error.
func iamErrorOf(t *testing.T, err error) *iamError {
	t.Helper()

	var apiErr smithy.APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("expected an API error, got %v", err)
	}

	var respErr *awshttp.ResponseError
	if !errors.As(err, &respErr) {
		t.Fatalf("no HTTP response in %v", err)
	}

	return &iamError{Code: apiErr.ErrorCode(), HTTPStatus: respErr.HTTPStatusCode(), Message: apiErr.ErrorMessage()}
}

// iamRefusals collects calls IAM must refuse, to assert them in one golden.
type iamRefusals map[string]*iamError

// add records err, which the call named name must have returned.
func (r iamRefusals) add(t *testing.T, name string, err error) {
	t.Helper()

	if err == nil {
		t.Errorf("%s: expected an error", name)

		return
	}

	r[name] = iamErrorOf(t, err)
}

// iamOK fails the test unless a call succeeded.
func iamOK[T any](t *testing.T) func(T, error) T {
	t.Helper()

	return func(out T, err error) T {
		t.Helper()

		if err != nil {
			t.Fatal(err)
		}

		return out
	}
}

// requireIAMIdentity checks what a golden cannot hold: the ID carries the
// prefix of its kind and the creation date lies within the test.
func requireIAMIdentity(t *testing.T, id *string, prefix string, created *time.Time, start time.Time) {
	t.Helper()

	if !strings.HasPrefix(aws.ToString(id), prefix) || len(aws.ToString(id)) < 16 {
		t.Errorf("ID %q: want the prefix %s", aws.ToString(id), prefix)
	}

	requireIAMDate(t, created, start)
}

// requireIAMDate fails unless date lies between start and now.
func requireIAMDate(t *testing.T, date *time.Time, start time.Time) {
	t.Helper()

	if got := aws.ToTime(date); got.Before(start.Add(-time.Second)) || got.After(time.Now().Add(time.Second)) {
		t.Errorf("date %v: want a time between %v and now", got, start)
	}
}

// createIAMTestPolicy creates a managed policy and deletes it, together with
// its extra versions, when the test ends.
func createIAMTestPolicy(t *testing.T, client *iam.Client, name, path string) string {
	t.Helper()

	out := iamOK[*iam.CreatePolicyOutput](t)(client.CreatePolicy(t.Context(), &iam.CreatePolicyInput{
		PolicyName: aws.String(name), Path: aws.String(path), PolicyDocument: aws.String(iamS3ReadPolicy),
	}))
	arn := out.Policy.Arn

	t.Cleanup(func() {
		ctx := context.Background()

		if versions, err := client.ListPolicyVersions(ctx, &iam.ListPolicyVersionsInput{PolicyArn: arn}); err == nil {
			for _, v := range versions.Versions {
				_, _ = client.DeletePolicyVersion(ctx, &iam.DeletePolicyVersionInput{PolicyArn: arn, VersionId: v.VersionId})
			}
		}

		_, _ = client.DeletePolicy(ctx, &iam.DeletePolicyInput{PolicyArn: arn})
	})

	return aws.ToString(arn)
}

// createIAMTestUser creates a user and, when the test ends, removes everything
// that would block its deletion before deleting it.
func createIAMTestUser(t *testing.T, client *iam.Client, name string) {
	t.Helper()

	iamOK[*iam.CreateUserOutput](t)(client.CreateUser(t.Context(), &iam.CreateUserInput{UserName: aws.String(name)}))
	t.Cleanup(func() { deleteIAMUserCompletely(client, name) })
}

// deleteIAMUserCompletely deletes a user together with its policies, keys,
// login profile and memberships, ignoring every error.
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

	if groups, err := client.ListGroupsForUser(ctx, &iam.ListGroupsForUserInput{UserName: user}); err == nil {
		for _, g := range groups.Groups {
			_, _ = client.RemoveUserFromGroup(ctx, &iam.RemoveUserFromGroupInput{UserName: user, GroupName: g.GroupName})
		}
	}

	_, _ = client.DeleteUser(ctx, &iam.DeleteUserInput{UserName: user})
}

// TestIAM_UserLifecycle renames a user that everything refers to, then removes
// what blocks its deletion one kind at a time.
func TestIAM_UserLifecycle(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()
	start := time.Now()
	old, renamed, group := aws.String("iam-user-old"), aws.String("iam-user-new"), aws.String("iam-user-group")
	refused := iamRefusals{}

	policy := aws.String(createIAMTestPolicy(t, client, "iam-user-policy", "/"))

	createIAMTestUser(t, client, "iam-user-other")
	t.Cleanup(func() {
		deleteIAMUserCompletely(client, aws.ToString(old))
		deleteIAMUserCompletely(client, aws.ToString(renamed))
		_, _ = client.DeleteGroup(context.Background(), &iam.DeleteGroupInput{GroupName: group})
	})

	created := iamOK[*iam.CreateUserOutput](t)(client.CreateUser(ctx, &iam.CreateUserInput{
		UserName: old, Path: aws.String("/iam-user/"),
		Tags: []types.Tag{{Key: aws.String("team"), Value: aws.String("a")}, {Key: aws.String("env"), Value: aws.String("dev")}},
	}))
	golden.New(t, iamIgnore).Assert(t.Name()+"_create", created)
	requireIAMIdentity(t, created.User.UserId, "AIDA", created.User.CreateDate, start)

	iamOK[*iam.CreateGroupOutput](t)(client.CreateGroup(ctx, &iam.CreateGroupInput{GroupName: group}))
	iamOK[*iam.AddUserToGroupOutput](t)(client.AddUserToGroup(ctx, &iam.AddUserToGroupInput{GroupName: group, UserName: old}))
	iamOK[*iam.AttachUserPolicyOutput](t)(client.AttachUserPolicy(ctx, &iam.AttachUserPolicyInput{UserName: old, PolicyArn: policy}))
	iamOK[*iam.PutUserPolicyOutput](t)(client.PutUserPolicy(ctx, &iam.PutUserPolicyInput{
		UserName: old, PolicyName: aws.String("inline"), PolicyDocument: aws.String(iamS3ReadPolicy),
	}))
	key := iamOK[*iam.CreateAccessKeyOutput](t)(client.CreateAccessKey(ctx, &iam.CreateAccessKeyInput{UserName: old}))
	iamOK[*iam.CreateLoginProfileOutput](t)(client.CreateLoginProfile(ctx, &iam.CreateLoginProfileInput{
		UserName: old, Password: aws.String(iamStrongPassword),
	}))

	_, err := client.CreateUser(ctx, &iam.CreateUserInput{UserName: old})
	refused.add(t, "create_duplicate", err)
	_, err = client.UpdateUser(ctx, &iam.UpdateUserInput{UserName: old, NewUserName: aws.String("iam-user-other")})
	refused.add(t, "rename_onto_existing_user", err)
	_, err = client.UpdateUser(ctx, &iam.UpdateUserInput{UserName: aws.String(iamMissing), NewUserName: aws.String("x")})
	refused.add(t, "rename_missing_user", err)

	// An update that names nothing new succeeds.
	iamOK[*iam.UpdateUserOutput](t)(client.UpdateUser(ctx, &iam.UpdateUserInput{UserName: old}))
	iamOK[*iam.UpdateUserOutput](t)(client.UpdateUser(ctx, &iam.UpdateUserInput{
		UserName: old, NewUserName: renamed, NewPath: aws.String("/iam-user-renamed/"),
	}))

	get := iamOK[*iam.GetUserOutput](t)(client.GetUser(ctx, &iam.GetUserInput{UserName: renamed}))
	golden.New(t, iamIgnore).Assert(t.Name()+"_get", get)

	members := iamOK[*iam.GetGroupOutput](t)(client.GetGroup(ctx, &iam.GetGroupInput{GroupName: group}))
	golden.New(t, iamIgnore).Assert(t.Name()+"_group_members", members)

	keys := iamOK[*iam.ListAccessKeysOutput](t)(client.ListAccessKeys(ctx, &iam.ListAccessKeysInput{UserName: renamed}))
	if len(keys.AccessKeyMetadata) != 1 || aws.ToString(keys.AccessKeyMetadata[0].AccessKeyId) != aws.ToString(key.AccessKey.AccessKeyId) ||
		aws.ToString(keys.AccessKeyMetadata[0].UserName) != aws.ToString(renamed) {
		t.Errorf("the access key did not follow the rename: %+v", keys.AccessKeyMetadata)
	}

	login := iamOK[*iam.GetLoginProfileOutput](t)(client.GetLoginProfile(ctx, &iam.GetLoginProfileInput{UserName: renamed}))
	if got := aws.ToString(login.LoginProfile.UserName); got != aws.ToString(renamed) {
		t.Errorf("login profile user = %q after the rename", got)
	}

	_, err = client.GetUser(ctx, &iam.GetUserInput{UserName: old})
	refused.add(t, "get_old_name", err)

	for _, blocker := range []struct {
		name   string
		remove func() error
	}{
		{"inline_policy", func() error {
			_, err := client.DeleteUserPolicy(ctx, &iam.DeleteUserPolicyInput{UserName: renamed, PolicyName: aws.String("inline")})

			return err
		}},
		{"attached_policy", func() error {
			_, err := client.DetachUserPolicy(ctx, &iam.DetachUserPolicyInput{UserName: renamed, PolicyArn: policy})

			return err
		}},
		{"access_key", func() error {
			_, err := client.DeleteAccessKey(ctx, &iam.DeleteAccessKeyInput{UserName: renamed, AccessKeyId: key.AccessKey.AccessKeyId})

			return err
		}},
		{"login_profile", func() error {
			_, err := client.DeleteLoginProfile(ctx, &iam.DeleteLoginProfileInput{UserName: renamed})

			return err
		}},
		{"group", func() error {
			_, err := client.RemoveUserFromGroup(ctx, &iam.RemoveUserFromGroupInput{GroupName: group, UserName: renamed})

			return err
		}},
	} {
		_, err := client.DeleteUser(ctx, &iam.DeleteUserInput{UserName: renamed})
		refused.add(t, "delete_with_"+blocker.name, err)

		if err := blocker.remove(); err != nil {
			t.Fatalf("removing %s: %v", blocker.name, err)
		}
	}

	iamOK[*iam.DeleteUserOutput](t)(client.DeleteUser(ctx, &iam.DeleteUserInput{UserName: renamed}))

	_, err = client.GetUser(ctx, &iam.GetUserInput{UserName: renamed})
	refused.add(t, "get_deleted", err)
	_, err = client.DeleteUser(ctx, &iam.DeleteUserInput{UserName: renamed})
	refused.add(t, "delete_deleted", err)

	golden.New(t).Assert(t.Name()+"_refused", refused)
}

func TestIAM_RoleLifecycle(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()
	start := time.Now()
	role, plain := aws.String("iam-role"), aws.String("iam-role-plain")
	refused := iamRefusals{}

	t.Cleanup(func() {
		_, _ = client.DeleteRole(context.Background(), &iam.DeleteRoleInput{RoleName: role})
		_, _ = client.DeleteRole(context.Background(), &iam.DeleteRoleInput{RoleName: plain})
	})

	created := iamOK[*iam.CreateRoleOutput](t)(client.CreateRole(ctx, &iam.CreateRoleInput{
		RoleName: role, Path: aws.String("/iam-role/"), Description: aws.String("before"), MaxSessionDuration: aws.Int32(7200),
		AssumeRolePolicyDocument: aws.String(iamTrustPolicy),
		Tags:                     []types.Tag{{Key: aws.String("team"), Value: aws.String("a")}, {Key: aws.String("env"), Value: aws.String("dev")}},
	}))
	golden.New(t, iamIgnore).Assert(t.Name()+"_create", created)
	requireIAMIdentity(t, created.Role.RoleId, "AROA", created.Role.CreateDate, start)

	defaults := iamOK[*iam.CreateRoleOutput](t)(client.CreateRole(ctx, &iam.CreateRoleInput{
		RoleName: plain, AssumeRolePolicyDocument: aws.String(iamTrustPolicy),
	}))
	golden.New(t, iamIgnore).Assert(t.Name()+"_create_defaults", defaults)

	_, err := client.CreateRole(ctx, &iam.CreateRoleInput{RoleName: role, AssumeRolePolicyDocument: aws.String(iamTrustPolicy)})
	refused.add(t, "create_duplicate", err)

	get := func() *iam.GetRoleOutput {
		t.Helper()

		out := iamOK[*iam.GetRoleOutput](t)(client.GetRole(ctx, &iam.GetRoleInput{RoleName: role}))

		document, err := url.QueryUnescape(aws.ToString(out.Role.AssumeRolePolicyDocument))
		if err != nil || !strings.HasPrefix(document, `{"Version"`) {
			t.Errorf("the trust policy does not decode to the document: %q, %v", document, err)
		}

		return out
	}

	// UpdateRole changes only what it is given.
	iamOK[*iam.UpdateRoleOutput](t)(client.UpdateRole(ctx, &iam.UpdateRoleInput{RoleName: role, Description: aws.String("after")}))
	golden.New(t, iamIgnore).Assert(t.Name()+"_description_updated", get())
	iamOK[*iam.UpdateRoleOutput](t)(client.UpdateRole(ctx, &iam.UpdateRoleInput{RoleName: role, MaxSessionDuration: aws.Int32(10800)}))
	golden.New(t, iamIgnore).Assert(t.Name()+"_duration_updated", get())
	iamOK[*iam.UpdateAssumeRolePolicyOutput](t)(client.UpdateAssumeRolePolicy(ctx, &iam.UpdateAssumeRolePolicyInput{
		RoleName: role, PolicyDocument: aws.String(strings.ReplaceAll(iamTrustPolicy, "ec2", "lambda")),
	}))
	golden.New(t, iamIgnore).Assert(t.Name()+"_trust_updated", get())

	// A listing encodes the trust policy as GetRole does.
	listed := iamOK[*iam.ListRolesOutput](t)(client.ListRoles(ctx, &iam.ListRolesInput{PathPrefix: aws.String("/iam-role/")}))
	if len(listed.Roles) != 1 ||
		aws.ToString(listed.Roles[0].AssumeRolePolicyDocument) != aws.ToString(get().Role.AssumeRolePolicyDocument) {
		t.Errorf("listed roles = %+v", listed.Roles)
	}

	iamOK[*iam.DeleteRoleOutput](t)(client.DeleteRole(ctx, &iam.DeleteRoleInput{RoleName: role}))

	_, err = client.GetRole(ctx, &iam.GetRoleInput{RoleName: role})
	refused.add(t, "get_deleted", err)
	_, err = client.DeleteRole(ctx, &iam.DeleteRoleInput{RoleName: role})
	refused.add(t, "delete_deleted", err)
	_, err = client.UpdateRole(ctx, &iam.UpdateRoleInput{RoleName: role, Description: aws.String("x")})
	refused.add(t, "update_deleted", err)
	_, err = client.UpdateAssumeRolePolicy(ctx, &iam.UpdateAssumeRolePolicyInput{RoleName: role, PolicyDocument: aws.String(iamTrustPolicy)})
	refused.add(t, "update_trust_of_deleted", err)

	golden.New(t).Assert(t.Name()+"_refused", refused)
}

// TestIAM_OwnAccessKeys leaves UserName out of the calls that then are about
// the user whose access key signs them.
func TestIAM_OwnAccessKeys(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()
	name := "iam-own-user"

	createIAMTestUser(t, client, name)
	key := iamOK[*iam.CreateAccessKeyOutput](t)(client.CreateAccessKey(ctx, &iam.CreateAccessKeyInput{UserName: &name})).AccessKey
	own := iam.NewFromConfig(awsConfig(t), func(o *iam.Options) {
		o.BaseEndpoint = aws.String(testEndpoint())
		o.Credentials = credentials.NewStaticCredentialsProvider(*key.AccessKeyId, *key.SecretAccessKey, "")
	})

	user := iamOK[*iam.GetUserOutput](t)(own.GetUser(ctx, &iam.GetUserInput{})).User
	second := iamOK[*iam.CreateAccessKeyOutput](t)(own.CreateAccessKey(ctx, &iam.CreateAccessKeyInput{})).AccessKey
	keys := iamOK[*iam.ListAccessKeysOutput](t)(own.ListAccessKeys(ctx, &iam.ListAccessKeysInput{})).AccessKeyMetadata
	iamOK[*iam.DeleteAccessKeyOutput](t)(own.DeleteAccessKey(ctx, &iam.DeleteAccessKeyInput{AccessKeyId: second.AccessKeyId}))

	if aws.ToString(user.UserName) != name || aws.ToString(second.UserName) != name || len(keys) != 2 {
		t.Errorf("user %q, key of %q, %d keys", aws.ToString(user.UserName), aws.ToString(second.UserName), len(keys))
	}

	// The key of the test configuration is no user's.
	refused := iamRefusals{}
	_, err := client.GetUser(ctx, &iam.GetUserInput{})
	refused.add(t, "get_user", err)
	_, err = client.CreateAccessKey(ctx, &iam.CreateAccessKeyInput{})
	refused.add(t, "create_access_key", err)
	_, err = client.ListAccessKeys(ctx, &iam.ListAccessKeysInput{})
	refused.add(t, "list_access_keys", err)

	golden.New(t).Assert(t.Name()+"_refused", refused)
}

func TestIAM_AccessKeys(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()
	start := time.Now()
	user, other := aws.String("iam-key-user"), aws.String("iam-key-other")

	createIAMTestUser(t, client, aws.ToString(user))
	createIAMTestUser(t, client, aws.ToString(other))

	first := iamOK[*iam.CreateAccessKeyOutput](t)(client.CreateAccessKey(ctx, &iam.CreateAccessKeyInput{UserName: user}))
	golden.New(t, iamIgnore).Assert(t.Name()+"_create", first)
	requireIAMDate(t, first.AccessKey.CreateDate, start)

	id := first.AccessKey.AccessKeyId
	if !strings.HasPrefix(aws.ToString(id), "AKIA") || len(aws.ToString(id)) != 20 || len(aws.ToString(first.AccessKey.SecretAccessKey)) != 40 {
		t.Errorf("key %q with a secret of %d characters", aws.ToString(id), len(aws.ToString(first.AccessKey.SecretAccessKey)))
	}

	second := iamOK[*iam.CreateAccessKeyOutput](t)(client.CreateAccessKey(ctx, &iam.CreateAccessKeyInput{UserName: user}))
	refused := iamRefusals{}

	_, err := client.CreateAccessKey(ctx, &iam.CreateAccessKeyInput{UserName: user})
	refused.add(t, "third_key", err)

	used := iamOK[*iam.GetAccessKeyLastUsedOutput](t)(client.GetAccessKeyLastUsed(ctx, &iam.GetAccessKeyLastUsedInput{AccessKeyId: id}))
	golden.New(t, iamIgnore).Assert(t.Name()+"_last_used", used)

	statusOf := func() types.StatusType {
		out := iamOK[*iam.ListAccessKeysOutput](t)(client.ListAccessKeys(ctx, &iam.ListAccessKeysInput{UserName: user}))
		for _, k := range out.AccessKeyMetadata {
			if aws.ToString(k.AccessKeyId) == aws.ToString(id) {
				requireIAMDate(t, k.CreateDate, start)

				return k.Status
			}
		}

		return ""
	}

	iamOK[*iam.UpdateAccessKeyOutput](t)(client.UpdateAccessKey(ctx, &iam.UpdateAccessKeyInput{
		UserName: user, AccessKeyId: id, Status: types.StatusTypeInactive,
	}))

	if got := statusOf(); got != types.StatusTypeInactive {
		t.Errorf("status = %q, want Inactive", got)
	}

	iamOK[*iam.UpdateAccessKeyOutput](t)(client.UpdateAccessKey(ctx, &iam.UpdateAccessKeyInput{
		UserName: user, AccessKeyId: id, Status: types.StatusTypeExpired,
	}))

	if got := statusOf(); got != types.StatusTypeExpired {
		t.Errorf("status = %q, want Expired", got)
	}

	// Without UserName IAM acts on the owner of the key.
	iamOK[*iam.UpdateAccessKeyOutput](t)(client.UpdateAccessKey(ctx, &iam.UpdateAccessKeyInput{AccessKeyId: id, Status: types.StatusTypeActive}))

	if got := statusOf(); got != types.StatusTypeActive {
		t.Errorf("status = %q, want Active", got)
	}

	// The message names the generated key, so only the code and status are compared.
	_, err = client.UpdateAccessKey(ctx, &iam.UpdateAccessKeyInput{UserName: other, AccessKeyId: id, Status: types.StatusTypeInactive})
	if got := iamErrorOf(t, err); got.Code != "NoSuchEntity" || got.HTTPStatus != 404 {
		t.Errorf("key of another user: got %s (%d), want NoSuchEntity (404)", got.Code, got.HTTPStatus)
	}

	for _, key := range []*string{id, second.AccessKey.AccessKeyId} {
		iamOK[*iam.DeleteAccessKeyOutput](t)(client.DeleteAccessKey(ctx, &iam.DeleteAccessKeyInput{UserName: user, AccessKeyId: key}))
	}

	left := iamOK[*iam.ListAccessKeysOutput](t)(client.ListAccessKeys(ctx, &iam.ListAccessKeysInput{UserName: user}))
	if len(left.AccessKeyMetadata) != 0 {
		t.Errorf("%d keys left after deleting both", len(left.AccessKeyMetadata))
	}

	unknown := aws.String("AKIAUNKNOWNKEY000000")
	_, err = client.DeleteAccessKey(ctx, &iam.DeleteAccessKeyInput{UserName: user, AccessKeyId: unknown})
	refused.add(t, "delete_unknown_key", err)
	_, err = client.UpdateAccessKey(ctx, &iam.UpdateAccessKeyInput{UserName: user, AccessKeyId: unknown, Status: types.StatusTypeInactive})
	refused.add(t, "update_unknown_key", err)
	_, err = client.GetAccessKeyLastUsed(ctx, &iam.GetAccessKeyLastUsedInput{AccessKeyId: unknown})
	refused.add(t, "last_used_unknown_key", err)
	_, err = client.CreateAccessKey(ctx, &iam.CreateAccessKeyInput{UserName: aws.String(iamMissing)})
	refused.add(t, "create_for_missing_user", err)
	_, err = client.ListAccessKeys(ctx, &iam.ListAccessKeysInput{UserName: aws.String(iamMissing)})
	refused.add(t, "list_of_missing_user", err)

	golden.New(t).Assert(t.Name()+"_refused", refused)
}

func TestIAM_LoginProfile(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()
	start := time.Now()
	user, missing := aws.String("iam-login-user"), aws.String(iamMissing)
	strong, weak := aws.String(iamStrongPassword), aws.String("password")
	refused := iamRefusals{}

	createIAMTestUser(t, client, aws.ToString(user))

	_, err := client.CreateLoginProfile(ctx, &iam.CreateLoginProfileInput{UserName: user, Password: weak})
	refused.add(t, "create_weak_password", err)

	created := iamOK[*iam.CreateLoginProfileOutput](t)(client.CreateLoginProfile(ctx, &iam.CreateLoginProfileInput{
		UserName: user, Password: strong, PasswordResetRequired: true,
	}))
	golden.New(t, iamIgnore).Assert(t.Name()+"_create", created)
	requireIAMDate(t, created.LoginProfile.CreateDate, start)

	_, err = client.CreateLoginProfile(ctx, &iam.CreateLoginProfileInput{UserName: user, Password: strong})
	refused.add(t, "create_duplicate", err)
	_, err = client.UpdateLoginProfile(ctx, &iam.UpdateLoginProfileInput{UserName: user, Password: weak})
	refused.add(t, "update_weak_password", err)
	// A missing user is reported even for a weak password.
	_, err = client.CreateLoginProfile(ctx, &iam.CreateLoginProfileInput{UserName: missing, Password: weak})
	refused.add(t, "create_for_missing_user", err)
	_, err = client.GetLoginProfile(ctx, &iam.GetLoginProfileInput{UserName: missing})
	refused.add(t, "get_of_missing_user", err)

	iamOK[*iam.UpdateLoginProfileOutput](t)(client.UpdateLoginProfile(ctx, &iam.UpdateLoginProfileInput{
		UserName: user, Password: aws.String("Another-Passw0rd!"), PasswordResetRequired: aws.Bool(false),
	}))

	got := iamOK[*iam.GetLoginProfileOutput](t)(client.GetLoginProfile(ctx, &iam.GetLoginProfileInput{UserName: user}))
	golden.New(t, iamIgnore).Assert(t.Name()+"_updated", got)

	iamOK[*iam.DeleteLoginProfileOutput](t)(client.DeleteLoginProfile(ctx, &iam.DeleteLoginProfileInput{UserName: user}))

	_, err = client.GetLoginProfile(ctx, &iam.GetLoginProfileInput{UserName: user})
	refused.add(t, "get_deleted", err)
	_, err = client.UpdateLoginProfile(ctx, &iam.UpdateLoginProfileInput{UserName: user, PasswordResetRequired: aws.Bool(true)})
	refused.add(t, "update_deleted", err)
	_, err = client.DeleteLoginProfile(ctx, &iam.DeleteLoginProfileInput{UserName: user})
	refused.add(t, "delete_deleted", err)

	golden.New(t).Assert(t.Name()+"_refused", refused)
}

func TestIAM_InstanceProfile(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()
	start := time.Now()
	role, spare := aws.String("iam-profile-role"), aws.String("iam-profile-spare-role")
	name, other := aws.String("iam-profile-b"), aws.String("iam-profile-a")
	refused := iamRefusals{}

	for _, r := range []*string{role, spare} {
		iamOK[*iam.CreateRoleOutput](t)(client.CreateRole(ctx, &iam.CreateRoleInput{RoleName: r, AssumeRolePolicyDocument: aws.String(iamTrustPolicy)}))
		t.Cleanup(func() {
			_, _ = client.DeleteRole(context.Background(), &iam.DeleteRoleInput{RoleName: r})
		})
	}

	created := iamOK[*iam.CreateInstanceProfileOutput](t)(client.CreateInstanceProfile(ctx, &iam.CreateInstanceProfileInput{
		InstanceProfileName: name, Path: aws.String("/iam-profile/"),
	}))
	golden.New(t, iamIgnore).Assert(t.Name()+"_create", created)
	requireIAMIdentity(t, created.InstanceProfile.InstanceProfileId, "AIPA", created.InstanceProfile.CreateDate, start)
	iamOK[*iam.CreateInstanceProfileOutput](t)(client.CreateInstanceProfile(ctx, &iam.CreateInstanceProfileInput{InstanceProfileName: other}))

	for profile, r := range map[*string]*string{name: role, other: spare} {
		t.Cleanup(func() {
			bg := context.Background()
			_, _ = client.RemoveRoleFromInstanceProfile(bg, &iam.RemoveRoleFromInstanceProfileInput{InstanceProfileName: profile, RoleName: r})
			_, _ = client.DeleteInstanceProfile(bg, &iam.DeleteInstanceProfileInput{InstanceProfileName: profile})
		})
		iamOK[*iam.AddRoleToInstanceProfileOutput](t)(client.AddRoleToInstanceProfile(ctx, &iam.AddRoleToInstanceProfileInput{
			InstanceProfileName: profile, RoleName: r,
		}))
	}

	// The trust policy of the role is encoded wherever a profile reports it.
	get := iamOK[*iam.GetInstanceProfileOutput](t)(client.GetInstanceProfile(ctx, &iam.GetInstanceProfileInput{InstanceProfileName: name}))
	golden.New(t, iamIgnore).Assert(t.Name()+"_get", get)
	forRole := iamOK[*iam.ListInstanceProfilesForRoleOutput](t)(client.ListInstanceProfilesForRole(ctx, &iam.ListInstanceProfilesForRoleInput{RoleName: role}))
	golden.New(t, iamIgnore).Assert(t.Name()+"_for_role", forRole)
	listed := iamOK[*iam.ListInstanceProfilesOutput](t)(client.ListInstanceProfiles(ctx, &iam.ListInstanceProfilesInput{PathPrefix: aws.String("/iam-profile/")}))
	golden.New(t, iamIgnore).Assert(t.Name()+"_list", listed)

	// A profile reports its role as it is now.
	iamOK[*iam.UpdateRoleOutput](t)(client.UpdateRole(ctx, &iam.UpdateRoleInput{RoleName: role, Description: aws.String("changed")}))
	iamOK[*iam.TagRoleOutput](t)(client.TagRole(ctx, &iam.TagRoleInput{RoleName: role, Tags: []types.Tag{{Key: aws.String("team"), Value: aws.String("a")}}}))

	current := iamOK[*iam.GetInstanceProfileOutput](t)(client.GetInstanceProfile(ctx, &iam.GetInstanceProfileInput{InstanceProfileName: name}))
	if held := current.InstanceProfile.Roles; len(held) != 1 || aws.ToString(held[0].Description) != "changed" || len(held[0].Tags) != 1 {
		t.Errorf("roles of the profile: %+v", held)
	}

	_, err := client.CreateInstanceProfile(ctx, &iam.CreateInstanceProfileInput{InstanceProfileName: name})
	refused.add(t, "create_duplicate", err)
	_, err = client.DeleteRole(ctx, &iam.DeleteRoleInput{RoleName: role})
	refused.add(t, "delete_role_in_profile", err)
	_, err = client.AddRoleToInstanceProfile(ctx, &iam.AddRoleToInstanceProfileInput{InstanceProfileName: name, RoleName: spare})
	refused.add(t, "add_second_role", err)
	_, err = client.DeleteInstanceProfile(ctx, &iam.DeleteInstanceProfileInput{InstanceProfileName: name})
	refused.add(t, "delete_with_role", err)
	_, err = client.RemoveRoleFromInstanceProfile(ctx, &iam.RemoveRoleFromInstanceProfileInput{InstanceProfileName: name, RoleName: spare})
	refused.add(t, "remove_role_it_does_not_hold", err)
	_, err = client.ListInstanceProfilesForRole(ctx, &iam.ListInstanceProfilesForRoleInput{RoleName: aws.String(iamMissing)})
	refused.add(t, "list_for_missing_role", err)

	iamOK[*iam.RemoveRoleFromInstanceProfileOutput](t)(client.RemoveRoleFromInstanceProfile(ctx, &iam.RemoveRoleFromInstanceProfileInput{
		InstanceProfileName: name, RoleName: role,
	}))
	_, err = client.AddRoleToInstanceProfile(ctx, &iam.AddRoleToInstanceProfileInput{InstanceProfileName: name, RoleName: aws.String(iamMissing)})
	refused.add(t, "add_missing_role", err)
	iamOK[*iam.DeleteInstanceProfileOutput](t)(client.DeleteInstanceProfile(ctx, &iam.DeleteInstanceProfileInput{InstanceProfileName: name}))

	_, err = client.GetInstanceProfile(ctx, &iam.GetInstanceProfileInput{InstanceProfileName: name})
	refused.add(t, "get_deleted", err)

	golden.New(t).Assert(t.Name()+"_refused", refused)
}

func TestIAM_OpenIDConnectProvider(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()
	start := time.Now()
	issuer := aws.String("https://token.actions.githubusercontent.com")

	var arns []string

	for _, u := range []*string{issuer, aws.String("https://oidc.example.com/b")} {
		out := iamOK[*iam.CreateOpenIDConnectProviderOutput](t)(client.CreateOpenIDConnectProvider(ctx, &iam.CreateOpenIDConnectProviderInput{
			Url: u, ClientIDList: []string{"sts.amazonaws.com", "second-client"},
			ThumbprintList: []string{"6938fd4d98bab03faadb97b34396831e3780aea1"},
		}))
		arns = append(arns, aws.ToString(out.OpenIDConnectProviderArn))

		t.Cleanup(func() {
			_, _ = client.DeleteOpenIDConnectProvider(context.Background(), &iam.DeleteOpenIDConnectProviderInput{
				OpenIDConnectProviderArn: out.OpenIDConnectProviderArn,
			})
		})
	}

	arn := aws.String(arns[0])
	get := func() *iam.GetOpenIDConnectProviderOutput {
		t.Helper()

		out := iamOK[*iam.GetOpenIDConnectProviderOutput](t)(client.GetOpenIDConnectProvider(ctx, &iam.GetOpenIDConnectProviderInput{
			OpenIDConnectProviderArn: arn,
		}))
		requireIAMDate(t, out.CreateDate, start)

		return out
	}

	golden.New(t, iamIgnore).Assert(t.Name()+"_get", get())

	listed := iamOK[*iam.ListOpenIDConnectProvidersOutput](t)(client.ListOpenIDConnectProviders(ctx, &iam.ListOpenIDConnectProvidersInput{}))

	var got []string
	for _, p := range listed.OpenIDConnectProviderList {
		got = append(got, aws.ToString(p.Arn))
	}

	if want := []string{arns[1], arns[0]}; !slices.Equal(got, want) {
		t.Errorf("providers = %v, want %v", got, want)
	}

	iamOK[*iam.UpdateOpenIDConnectProviderThumbprintOutput](t)(client.UpdateOpenIDConnectProviderThumbprint(ctx, &iam.UpdateOpenIDConnectProviderThumbprintInput{
		OpenIDConnectProviderArn: arn, ThumbprintList: []string{"a031c46782e6e6c662c2c87c76da9aa62ccabd8e"},
	}))
	golden.New(t, iamIgnore).Assert(t.Name()+"_updated", get())

	refused := iamRefusals{}

	_, err := client.CreateOpenIDConnectProvider(ctx, &iam.CreateOpenIDConnectProviderInput{Url: issuer})
	refused.add(t, "create_duplicate", err)

	short := []string{"6938fd4d98bab03faadb97b34396831e3780aea"}
	_, err = client.CreateOpenIDConnectProvider(ctx, &iam.CreateOpenIDConnectProviderInput{Url: aws.String("http://oidc.example.com/c")})
	refused.add(t, "create_without_https", err)
	_, err = client.CreateOpenIDConnectProvider(ctx, &iam.CreateOpenIDConnectProviderInput{
		Url: aws.String("https://oidc.example.com/c"), ThumbprintList: short,
	})
	refused.add(t, "create_short_thumbprint", err)
	_, err = client.UpdateOpenIDConnectProviderThumbprint(ctx, &iam.UpdateOpenIDConnectProviderThumbprintInput{
		OpenIDConnectProviderArn: arn, ThumbprintList: short,
	})
	refused.add(t, "update_short_thumbprint", err)

	iamOK[*iam.DeleteOpenIDConnectProviderOutput](t)(client.DeleteOpenIDConnectProvider(ctx, &iam.DeleteOpenIDConnectProviderInput{
		OpenIDConnectProviderArn: arn,
	}))
	_, err = client.GetOpenIDConnectProvider(ctx, &iam.GetOpenIDConnectProviderInput{OpenIDConnectProviderArn: arn})
	refused.add(t, "get_deleted", err)
	_, err = client.DeleteOpenIDConnectProvider(ctx, &iam.DeleteOpenIDConnectProviderInput{OpenIDConnectProviderArn: arn})
	refused.add(t, "delete_deleted", err)

	golden.New(t).Assert(t.Name()+"_refused", refused)
}

// TestIAM_ListingsLeaveOut lists a tagged user, role and policy: listings do
// not answer tags, nor the description of a policy.
func TestIAM_ListingsLeaveOut(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()
	name, path := aws.String("iam-listed-entity"), aws.String("/iam-listed/")
	tags := []types.Tag{{Key: aws.String("team"), Value: aws.String("a")}}

	iamOK[*iam.CreateUserOutput](t)(client.CreateUser(ctx, &iam.CreateUserInput{UserName: name, Path: path, Tags: tags}))
	iamOK[*iam.CreateRoleOutput](t)(client.CreateRole(ctx, &iam.CreateRoleInput{
		RoleName: name, Path: path, Tags: tags, AssumeRolePolicyDocument: aws.String(iamTrustPolicy),
	}))
	policy := iamOK[*iam.CreatePolicyOutput](t)(client.CreatePolicy(ctx, &iam.CreatePolicyInput{
		PolicyName: name, Path: path, Tags: tags, Description: aws.String("described"), PolicyDocument: aws.String(iamS3ReadPolicy),
	}))
	t.Cleanup(func() {
		bg := context.Background()
		_, _ = client.DeleteUser(bg, &iam.DeleteUserInput{UserName: name})
		_, _ = client.DeleteRole(bg, &iam.DeleteRoleInput{RoleName: name})
		_, _ = client.DeletePolicy(bg, &iam.DeletePolicyInput{PolicyArn: policy.Policy.Arn})
	})

	users := iamOK[*iam.ListUsersOutput](t)(client.ListUsers(ctx, &iam.ListUsersInput{PathPrefix: path}))
	golden.New(t, iamIgnore).Assert(t.Name()+"_users", users)
	roles := iamOK[*iam.ListRolesOutput](t)(client.ListRoles(ctx, &iam.ListRolesInput{PathPrefix: path}))
	golden.New(t, iamIgnore).Assert(t.Name()+"_roles", roles)
	policies := iamOK[*iam.ListPoliciesOutput](t)(client.ListPolicies(ctx, &iam.ListPoliciesInput{PathPrefix: path}))
	golden.New(t, iamIgnore).Assert(t.Name()+"_policies", policies)
}

// TestIAM_CreateParameters creates and updates entities with names, paths,
// descriptions, session durations and tags outside what IAM accepts.
func TestIAM_CreateParameters(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()
	role := aws.String("iam-params-role")
	refused := iamRefusals{}

	iamOK[*iam.CreateRoleOutput](t)(client.CreateRole(ctx, &iam.CreateRoleInput{RoleName: role, AssumeRolePolicyDocument: aws.String(iamTrustPolicy)}))
	t.Cleanup(func() {
		_, _ = client.DeleteRole(context.Background(), &iam.DeleteRoleInput{RoleName: role})
	})

	long := func(n int) *string { return aws.String(strings.Repeat("n", n)) }
	name, badPath := aws.String("iam-params-refused"), aws.String("no-slash")
	emptyKey := []types.Tag{{Key: aws.String(""), Value: aws.String("v")}}
	trust := aws.String(iamTrustPolicy)
	document := aws.String(iamS3ReadPolicy)

	user := func(label string, in *iam.CreateUserInput) {
		_, err := client.CreateUser(ctx, in)
		refused.add(t, "user_"+label, err)
	}
	roleWith := func(label string, in *iam.CreateRoleInput) {
		in.AssumeRolePolicyDocument = trust
		_, err := client.CreateRole(ctx, in)
		refused.add(t, "role_"+label, err)
	}
	policy := func(label string, in *iam.CreatePolicyInput) {
		in.PolicyDocument = document
		_, err := client.CreatePolicy(ctx, in)
		refused.add(t, "policy_"+label, err)
	}
	profile := func(label string, in *iam.CreateInstanceProfileInput) {
		_, err := client.CreateInstanceProfile(ctx, in)
		refused.add(t, "profile_"+label, err)
	}
	update := func(label string, in *iam.UpdateRoleInput) {
		in.RoleName = role
		_, err := client.UpdateRole(ctx, in)
		refused.add(t, "update_role_"+label, err)
	}

	user("long_name", &iam.CreateUserInput{UserName: long(65)})
	user("bad_name", &iam.CreateUserInput{UserName: aws.String("bad name")})
	user("bad_path", &iam.CreateUserInput{UserName: name, Path: badPath})
	user("empty_tag_key", &iam.CreateUserInput{UserName: name, Tags: emptyKey})
	roleWith("long_name", &iam.CreateRoleInput{RoleName: long(65)})
	roleWith("bad_path", &iam.CreateRoleInput{RoleName: name, Path: badPath})
	roleWith("long_description", &iam.CreateRoleInput{RoleName: name, Description: long(1001)})
	roleWith("short_session", &iam.CreateRoleInput{RoleName: name, MaxSessionDuration: aws.Int32(3599)})
	roleWith("long_session", &iam.CreateRoleInput{RoleName: name, MaxSessionDuration: aws.Int32(43201)})
	roleWith("empty_tag_key", &iam.CreateRoleInput{RoleName: name, Tags: emptyKey})
	update("short_session", &iam.UpdateRoleInput{MaxSessionDuration: aws.Int32(0)})
	update("long_description", &iam.UpdateRoleInput{Description: long(1001)})
	policy("long_name", &iam.CreatePolicyInput{PolicyName: long(129)})
	policy("bad_path", &iam.CreatePolicyInput{PolicyName: name, Path: badPath})
	policy("long_description", &iam.CreatePolicyInput{PolicyName: name, Description: long(1001)})
	policy("empty_tag_key", &iam.CreatePolicyInput{PolicyName: name, Tags: emptyKey})
	profile("long_name", &iam.CreateInstanceProfileInput{InstanceProfileName: long(129)})
	profile("bad_path", &iam.CreateInstanceProfileInput{InstanceProfileName: name, Path: badPath})

	_, err := client.TagRole(ctx, &iam.TagRoleInput{RoleName: role, Tags: emptyKey})
	refused.add(t, "tag_role_empty_key", err)
	_, err = client.UntagRole(ctx, &iam.UntagRoleInput{RoleName: role, TagKeys: []string{""}})
	refused.add(t, "untag_role_empty_key", err)
	_, err = client.TagRole(ctx, &iam.TagRoleInput{RoleName: aws.String(iamMissing), Tags: []types.Tag{{Key: aws.String("k"), Value: aws.String("v")}}})
	refused.add(t, "tag_missing_role", err)

	// The messages repeat the refused description, which would bury the golden.
	for _, r := range refused {
		r.Message = strings.ReplaceAll(r.Message, *long(1001), "<1001 characters>")
	}

	golden.New(t).Assert(t.Name()+"_refused", refused)
}

// TestIAM_NamesIgnoreCase addresses a user, a role and an instance profile by
// other spellings of their names: IAM does not distinguish names by case, and
// answers with the spelling they were created with.
func TestIAM_NamesIgnoreCase(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()
	user, role, profile, policy := "iam-Case-User", "iam-Case-Role", "iam-Case-Profile", "iam-Case-Policy"
	lower, upper := strings.ToLower, strings.ToUpper
	refused := iamRefusals{}

	createIAMTestUser(t, client, user)
	createIAMTestPolicy(t, client, policy, "/")
	iamOK[*iam.CreateRoleOutput](t)(client.CreateRole(ctx, &iam.CreateRoleInput{RoleName: &role, AssumeRolePolicyDocument: aws.String(iamTrustPolicy)}))
	iamOK[*iam.CreateInstanceProfileOutput](t)(client.CreateInstanceProfile(ctx, &iam.CreateInstanceProfileInput{InstanceProfileName: &profile}))
	t.Cleanup(func() {
		bg := context.Background()
		_, _ = client.RemoveRoleFromInstanceProfile(bg, &iam.RemoveRoleFromInstanceProfileInput{InstanceProfileName: &profile, RoleName: &role})
		_, _ = client.DeleteInstanceProfile(bg, &iam.DeleteInstanceProfileInput{InstanceProfileName: &profile})
		_, _ = client.DeleteRolePolicy(bg, &iam.DeleteRolePolicyInput{RoleName: &role, PolicyName: aws.String("inline")})
		_, _ = client.DeleteRole(bg, &iam.DeleteRoleInput{RoleName: &role})
	})

	iamOK[*iam.AddRoleToInstanceProfileOutput](t)(client.AddRoleToInstanceProfile(ctx, &iam.AddRoleToInstanceProfileInput{
		InstanceProfileName: aws.String(lower(profile)), RoleName: aws.String(lower(role)),
	}))
	iamOK[*iam.PutRolePolicyOutput](t)(client.PutRolePolicy(ctx, &iam.PutRolePolicyInput{
		RoleName: aws.String(upper(role)), PolicyName: aws.String("inline"), PolicyDocument: aws.String(iamS3ReadPolicy),
	}))

	gotUser := iamOK[*iam.GetUserOutput](t)(client.GetUser(ctx, &iam.GetUserInput{UserName: aws.String(upper(user))}))
	gotRole := iamOK[*iam.GetRoleOutput](t)(client.GetRole(ctx, &iam.GetRoleInput{RoleName: aws.String(lower(role))}))
	inline := iamOK[*iam.GetRolePolicyOutput](t)(client.GetRolePolicy(ctx, &iam.GetRolePolicyInput{
		RoleName: aws.String(lower(role)), PolicyName: aws.String("inline"),
	}))
	gotProfile := iamOK[*iam.GetInstanceProfileOutput](t)(client.GetInstanceProfile(ctx, &iam.GetInstanceProfileInput{
		InstanceProfileName: aws.String(upper(profile)),
	}))

	if len(gotProfile.InstanceProfile.Roles) != 1 {
		t.Fatalf("roles of the profile: %+v", gotProfile.InstanceProfile.Roles)
	}

	got := []string{
		aws.ToString(gotUser.User.UserName), aws.ToString(gotRole.Role.RoleName), aws.ToString(inline.RoleName),
		aws.ToString(gotProfile.InstanceProfile.Roles[0].RoleName),
	}
	if want := []string{user, role, role, role}; !slices.Equal(got, want) {
		t.Errorf("names = %v, want %v", got, want)
	}

	_, err := client.CreateUser(ctx, &iam.CreateUserInput{UserName: aws.String(upper(user))})
	refused.add(t, "user_in_another_case", err)
	_, err = client.CreateRole(ctx, &iam.CreateRoleInput{RoleName: aws.String(lower(role)), AssumeRolePolicyDocument: aws.String(iamTrustPolicy)})
	refused.add(t, "role_in_another_case", err)
	_, err = client.CreateInstanceProfile(ctx, &iam.CreateInstanceProfileInput{InstanceProfileName: aws.String(lower(profile))})
	refused.add(t, "profile_in_another_case", err)
	_, err = client.CreatePolicy(ctx, &iam.CreatePolicyInput{
		PolicyName: aws.String(lower(policy)), Path: aws.String("/other/"), PolicyDocument: aws.String(iamS3ReadPolicy),
	})
	refused.add(t, "policy_under_another_path", err)

	golden.New(t).Assert(t.Name()+"_refused", refused)
}
