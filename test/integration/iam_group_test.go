//go:build integration

package integration

import (
	"context"
	"errors"
	"net/url"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	"github.com/aws/aws-sdk-go-v2/service/iam"
	"github.com/aws/smithy-go"
	"github.com/sivchari/golden"
)

// iamGroupIgnore lists the dynamic fields of IAM group responses. Arn and Path
// are deterministic and stay in the goldens.
var iamGroupIgnore = []string{"ResultMetadata", "GroupId", "UserId", "CreateDate", "PolicyId", "UpdateDate"}

const iamS3ReadPolicy = `{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Action":"s3:GetObject","Resource":"*"}]}`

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

// createIAMTestUser creates a user and deletes it when the test ends.
func createIAMTestUser(t *testing.T, client *iam.Client, name string) {
	t.Helper()

	if _, err := client.CreateUser(t.Context(), &iam.CreateUserInput{UserName: aws.String(name)}); err != nil {
		t.Fatalf("failed to create user %s: %v", name, err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteUser(context.Background(), &iam.DeleteUserInput{UserName: aws.String(name)})
	})
}

// createIAMTestGroup creates a group and, when the test ends, empties and
// deletes it. It must be called after the users it will hold are created so
// that it is cleaned up before them.
func createIAMTestGroup(t *testing.T, client *iam.Client, name, path string) *iam.CreateGroupOutput {
	t.Helper()

	in := &iam.CreateGroupInput{GroupName: aws.String(name)}
	if path != "" {
		in.Path = aws.String(path)
	}

	out, err := client.CreateGroup(t.Context(), in)
	if err != nil {
		t.Fatalf("failed to create group %s: %v", name, err)
	}

	t.Cleanup(func() {
		ctx := context.Background()

		if got, err := client.GetGroup(ctx, &iam.GetGroupInput{GroupName: aws.String(name)}); err == nil {
			for _, u := range got.Users {
				_, _ = client.RemoveUserFromGroup(ctx, &iam.RemoveUserFromGroupInput{GroupName: aws.String(name), UserName: u.UserName})
			}
		}

		if attached, err := client.ListAttachedGroupPolicies(ctx, &iam.ListAttachedGroupPoliciesInput{GroupName: aws.String(name)}); err == nil {
			for _, p := range attached.AttachedPolicies {
				_, _ = client.DetachGroupPolicy(ctx, &iam.DetachGroupPolicyInput{GroupName: aws.String(name), PolicyArn: p.PolicyArn})
			}
		}

		if inline, err := client.ListGroupPolicies(ctx, &iam.ListGroupPoliciesInput{GroupName: aws.String(name)}); err == nil {
			for _, p := range inline.PolicyNames {
				_, _ = client.DeleteGroupPolicy(ctx, &iam.DeleteGroupPolicyInput{GroupName: aws.String(name), PolicyName: aws.String(p)})
			}
		}

		_, _ = client.DeleteGroup(ctx, &iam.DeleteGroupInput{GroupName: aws.String(name)})
	})

	return out
}

func TestIAM_GroupLifecycle(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()
	ignore := golden.WithIgnoreFields(iamGroupIgnore...)

	const (
		userName  = "iam-grp-life-user"
		groupName = "iam-grp-life-group"
	)

	createIAMTestUser(t, client, userName)

	created := createIAMTestGroup(t, client, groupName, "/iam-grp-life/")
	golden.New(t, ignore).Assert(t.Name()+"_create", created)

	if id := aws.ToString(created.Group.GroupId); len(id) != 21 || id[:4] != "AGPA" {
		t.Errorf("GroupId %q: want 21 characters starting with AGPA", id)
	}

	empty, err := client.GetGroup(ctx, &iam.GetGroupInput{GroupName: aws.String(groupName)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_get_empty", empty)

	if _, err := client.AddUserToGroup(ctx, &iam.AddUserToGroupInput{
		GroupName: aws.String(groupName), UserName: aws.String(userName),
	}); err != nil {
		t.Fatal(err)
	}

	// Adding a member twice leaves one membership.
	if _, err := client.AddUserToGroup(ctx, &iam.AddUserToGroupInput{
		GroupName: aws.String(groupName), UserName: aws.String(userName),
	}); err != nil {
		t.Fatal(err)
	}

	withUser, err := client.GetGroup(ctx, &iam.GetGroupInput{GroupName: aws.String(groupName)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_get_with_user", withUser)

	forUser, err := client.ListGroupsForUser(ctx, &iam.ListGroupsForUserInput{UserName: aws.String(userName)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_list_for_user", forUser)

	listed, err := client.ListGroups(ctx, &iam.ListGroupsInput{PathPrefix: aws.String("/iam-grp-life/")})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_list", listed)

	none, err := client.ListGroups(ctx, &iam.ListGroupsInput{PathPrefix: aws.String("/iam-grp-life-other/")})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_list_other_prefix", none)

	if _, err := client.RemoveUserFromGroup(ctx, &iam.RemoveUserFromGroupInput{
		GroupName: aws.String(groupName), UserName: aws.String(userName),
	}); err != nil {
		t.Fatal(err)
	}

	// Removing a user who is no longer a member is not an error.
	if _, err := client.RemoveUserFromGroup(ctx, &iam.RemoveUserFromGroupInput{
		GroupName: aws.String(groupName), UserName: aws.String(userName),
	}); err != nil {
		t.Fatal(err)
	}

	afterRemove, err := client.ListGroupsForUser(ctx, &iam.ListGroupsForUserInput{UserName: aws.String(userName)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_list_for_user_after_remove", afterRemove)

	if _, err := client.DeleteGroup(ctx, &iam.DeleteGroupInput{GroupName: aws.String(groupName)}); err != nil {
		t.Fatal(err)
	}

	_, err = client.GetGroup(ctx, &iam.GetGroupInput{GroupName: aws.String(groupName)})
	if err == nil {
		t.Fatal("expected NoSuchEntity after DeleteGroup")
	}

	golden.New(t).Assert(t.Name()+"_get_deleted", iamErrorOf(t, err))
}

func TestIAM_GroupErrors(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()

	const (
		userName  = "iam-grp-err-user"
		groupName = "iam-grp-err-group"
	)

	createIAMTestUser(t, client, userName)
	createIAMTestGroup(t, client, groupName, "")

	if _, err := client.AddUserToGroup(ctx, &iam.AddUserToGroupInput{
		GroupName: aws.String(groupName), UserName: aws.String(userName),
	}); err != nil {
		t.Fatal(err)
	}

	cases := map[string]func() error{
		"create_duplicate": func() error {
			_, err := client.CreateGroup(ctx, &iam.CreateGroupInput{GroupName: aws.String(groupName)})

			return err
		},
		// IAM names are not distinguished by case.
		"create_duplicate_other_case": func() error {
			_, err := client.CreateGroup(ctx, &iam.CreateGroupInput{GroupName: aws.String("IAM-GRP-ERR-GROUP")})

			return err
		},
		"create_invalid_name": func() error {
			_, err := client.CreateGroup(ctx, &iam.CreateGroupInput{GroupName: aws.String("bad name!")})

			return err
		},
		"create_invalid_path": func() error {
			_, err := client.CreateGroup(ctx, &iam.CreateGroupInput{GroupName: aws.String("iam-grp-err-path"), Path: aws.String("no-slashes")})

			return err
		},
		"get_missing": func() error {
			_, err := client.GetGroup(ctx, &iam.GetGroupInput{GroupName: aws.String("iam-grp-err-missing")})

			return err
		},
		"delete_missing": func() error {
			_, err := client.DeleteGroup(ctx, &iam.DeleteGroupInput{GroupName: aws.String("iam-grp-err-missing")})

			return err
		},
		"delete_with_user": func() error {
			_, err := client.DeleteGroup(ctx, &iam.DeleteGroupInput{GroupName: aws.String(groupName)})

			return err
		},
		"delete_user_in_group": func() error {
			_, err := client.DeleteUser(ctx, &iam.DeleteUserInput{UserName: aws.String(userName)})

			return err
		},
		"add_missing_group": func() error {
			_, err := client.AddUserToGroup(ctx, &iam.AddUserToGroupInput{GroupName: aws.String("iam-grp-err-missing"), UserName: aws.String(userName)})

			return err
		},
		"add_missing_user": func() error {
			_, err := client.AddUserToGroup(ctx, &iam.AddUserToGroupInput{GroupName: aws.String(groupName), UserName: aws.String("iam-grp-err-no-user")})

			return err
		},
		"remove_missing_user": func() error {
			_, err := client.RemoveUserFromGroup(ctx, &iam.RemoveUserFromGroupInput{GroupName: aws.String(groupName), UserName: aws.String("iam-grp-err-no-user")})

			return err
		},
		"remove_missing_group": func() error {
			_, err := client.RemoveUserFromGroup(ctx, &iam.RemoveUserFromGroupInput{GroupName: aws.String("iam-grp-err-missing"), UserName: aws.String(userName)})

			return err
		},
		"list_for_missing_user": func() error {
			_, err := client.ListGroupsForUser(ctx, &iam.ListGroupsForUserInput{UserName: aws.String("iam-grp-err-no-user")})

			return err
		},
		"list_invalid_marker": func() error {
			_, err := client.ListGroups(ctx, &iam.ListGroupsInput{Marker: aws.String("not-a-marker")})

			return err
		},
		"list_max_items_too_large": func() error {
			_, err := client.ListGroups(ctx, &iam.ListGroupsInput{MaxItems: aws.Int32(1001)})

			return err
		},
		"list_invalid_path_prefix": func() error {
			_, err := client.ListGroups(ctx, &iam.ListGroupsInput{PathPrefix: aws.String("no-slash")})

			return err
		},
	}

	got := make(map[string]*iamError, len(cases))

	for name, call := range cases {
		err := call()
		if err == nil {
			t.Errorf("%s: expected an error", name)

			continue
		}

		got[name] = iamErrorOf(t, err)
	}

	golden.New(t).Assert(t.Name(), got)
}

func TestIAM_GroupCaseInsensitiveNames(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()

	createIAMTestGroup(t, client, "Iam-Grp-Case", "")

	got, err := client.GetGroup(ctx, &iam.GetGroupInput{GroupName: aws.String("iam-grp-case")})
	if err != nil {
		t.Fatalf("GetGroup by another case: %v", err)
	}

	if name := aws.ToString(got.Group.GroupName); name != "Iam-Grp-Case" {
		t.Errorf("GroupName: got %q, want the name the group was created with", name)
	}

	if _, err := client.PutGroupPolicy(ctx, &iam.PutGroupPolicyInput{
		GroupName: aws.String("IAM-GRP-CASE"), PolicyName: aws.String("inline"), PolicyDocument: aws.String(iamS3ReadPolicy),
	}); err != nil {
		t.Fatalf("PutGroupPolicy by another case: %v", err)
	}

	// Actions that echo the group name report the stored name, not the request's.
	policy, err := client.GetGroupPolicy(ctx, &iam.GetGroupPolicyInput{GroupName: aws.String("iam-grp-case"), PolicyName: aws.String("inline")})
	if err != nil {
		t.Fatalf("GetGroupPolicy by another case: %v", err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_get_group_policy", policy)
}

// TestIAM_GroupNumericNames covers names the Query dispatcher would otherwise
// read as JSON numbers.
func TestIAM_GroupNumericNames(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()
	ignore := golden.WithIgnoreFields(iamGroupIgnore...)

	const (
		userName  = "20240229"
		groupName = "12345678901234567890"
	)

	createIAMTestUser(t, client, userName)
	createIAMTestGroup(t, client, groupName, "")

	if _, err := client.AddUserToGroup(ctx, &iam.AddUserToGroupInput{
		GroupName: aws.String(groupName), UserName: aws.String(userName),
	}); err != nil {
		t.Fatal(err)
	}

	got, err := client.GetGroup(ctx, &iam.GetGroupInput{GroupName: aws.String(groupName)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name(), got)
}

func TestIAM_ListGroupsPaging(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()
	ignore := golden.WithIgnoreFields(append(iamGroupIgnore, "Marker")...)

	const path = "/iam-grp-page/"

	for _, name := range []string{"iam-grp-page-c", "iam-grp-page-a", "iam-grp-page-b"} {
		createIAMTestGroup(t, client, name, path)
	}

	first, err := client.ListGroups(ctx, &iam.ListGroupsInput{PathPrefix: aws.String(path), MaxItems: aws.Int32(2)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_first", first)

	if !first.IsTruncated || aws.ToString(first.Marker) == "" {
		t.Fatalf("first page: want IsTruncated with a Marker, got truncated=%v marker=%q", first.IsTruncated, aws.ToString(first.Marker))
	}

	second, err := client.ListGroups(ctx, &iam.ListGroupsInput{PathPrefix: aws.String(path), MaxItems: aws.Int32(2), Marker: first.Marker})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_second", second)

	if second.IsTruncated || second.Marker != nil {
		t.Errorf("second page: want the end of the list, got truncated=%v marker=%q", second.IsTruncated, aws.ToString(second.Marker))
	}
}

func TestIAM_GetGroupUsersPaging(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()
	ignore := golden.WithIgnoreFields(append(iamGroupIgnore, "Marker")...)

	const groupName = "iam-grp-members-page"

	users := []string{"iam-grp-members-c", "iam-grp-members-a", "iam-grp-members-b"}
	for _, u := range users {
		createIAMTestUser(t, client, u)
	}

	createIAMTestGroup(t, client, groupName, "")

	for _, u := range users {
		if _, err := client.AddUserToGroup(ctx, &iam.AddUserToGroupInput{
			GroupName: aws.String(groupName), UserName: aws.String(u),
		}); err != nil {
			t.Fatal(err)
		}
	}

	first, err := client.GetGroup(ctx, &iam.GetGroupInput{GroupName: aws.String(groupName), MaxItems: aws.Int32(2)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_first", first)

	second, err := client.GetGroup(ctx, &iam.GetGroupInput{GroupName: aws.String(groupName), MaxItems: aws.Int32(2), Marker: first.Marker})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_second", second)
}

func TestIAM_GroupManagedPolicies(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()
	ignore := golden.WithIgnoreFields(iamGroupIgnore...)

	const (
		groupName  = "iam-grp-managed"
		policyName = "iam-grp-managed-policy"
	)

	createIAMTestGroup(t, client, groupName, "")

	policy, err := client.CreatePolicy(ctx, &iam.CreatePolicyInput{
		PolicyName:     aws.String(policyName),
		PolicyDocument: aws.String(iamS3ReadPolicy),
		Path:           aws.String("/iam-grp-managed/"),
	})
	if err != nil {
		t.Fatal(err)
	}

	policyArn := policy.Policy.Arn

	t.Cleanup(func() {
		_, _ = client.DeletePolicy(context.Background(), &iam.DeletePolicyInput{PolicyArn: policyArn})
	})

	t.Cleanup(func() {
		_, _ = client.DetachGroupPolicy(context.Background(), &iam.DetachGroupPolicyInput{GroupName: aws.String(groupName), PolicyArn: policyArn})
	})

	for range 2 { // attaching twice is idempotent
		if _, err := client.AttachGroupPolicy(ctx, &iam.AttachGroupPolicyInput{GroupName: aws.String(groupName), PolicyArn: policyArn}); err != nil {
			t.Fatal(err)
		}
	}

	attached, err := client.ListAttachedGroupPolicies(ctx, &iam.ListAttachedGroupPoliciesInput{GroupName: aws.String(groupName)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_list", attached)

	filtered, err := client.ListAttachedGroupPolicies(ctx, &iam.ListAttachedGroupPoliciesInput{
		GroupName: aws.String(groupName), PathPrefix: aws.String("/other/"),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_list_other_prefix", filtered)

	got, err := client.GetPolicy(ctx, &iam.GetPolicyInput{PolicyArn: policyArn})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_policy", got)

	errs := map[string]*iamError{}

	_, err = client.DeleteGroup(ctx, &iam.DeleteGroupInput{GroupName: aws.String(groupName)})
	errs["delete_group_with_attached_policy"] = iamErrorOf(t, err)

	_, err = client.DeletePolicy(ctx, &iam.DeletePolicyInput{PolicyArn: policyArn})
	errs["delete_policy_attached_to_group"] = iamErrorOf(t, err)

	_, err = client.AttachGroupPolicy(ctx, &iam.AttachGroupPolicyInput{
		GroupName: aws.String(groupName), PolicyArn: aws.String("arn:aws:iam::123456789012:policy/iam-grp-managed-missing"),
	})
	errs["attach_missing_policy"] = iamErrorOf(t, err)

	_, err = client.AttachGroupPolicy(ctx, &iam.AttachGroupPolicyInput{GroupName: aws.String("iam-grp-managed-missing"), PolicyArn: policyArn})
	errs["attach_to_missing_group"] = iamErrorOf(t, err)

	_, err = client.AttachGroupPolicy(ctx, &iam.AttachGroupPolicyInput{GroupName: aws.String(groupName), PolicyArn: aws.String("not-an-arn-at-all-1234")})
	errs["attach_invalid_arn"] = iamErrorOf(t, err)

	_, err = client.ListAttachedGroupPolicies(ctx, &iam.ListAttachedGroupPoliciesInput{GroupName: aws.String("iam-grp-managed-missing")})
	errs["list_attached_missing_group"] = iamErrorOf(t, err)

	if _, err := client.DetachGroupPolicy(ctx, &iam.DetachGroupPolicyInput{GroupName: aws.String(groupName), PolicyArn: policyArn}); err != nil {
		t.Fatal(err)
	}

	_, err = client.DetachGroupPolicy(ctx, &iam.DetachGroupPolicyInput{GroupName: aws.String(groupName), PolicyArn: policyArn})
	errs["detach_not_attached"] = iamErrorOf(t, err)

	golden.New(t).Assert(t.Name()+"_errors", errs)

	after, err := client.ListAttachedGroupPolicies(ctx, &iam.ListAttachedGroupPoliciesInput{GroupName: aws.String(groupName)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_list_after_detach", after)
}

func TestIAM_GroupInlinePolicies(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()
	ignore := golden.WithIgnoreFields(iamGroupIgnore...)

	const (
		groupName  = "iam-grp-inline"
		policyName = "iam-grp-inline-policy"
	)

	createIAMTestGroup(t, client, groupName, "")

	if _, err := client.PutGroupPolicy(ctx, &iam.PutGroupPolicyInput{
		GroupName: aws.String(groupName), PolicyName: aws.String(policyName), PolicyDocument: aws.String(iamS3ReadPolicy),
	}); err != nil {
		t.Fatal(err)
	}

	// Putting the same name again replaces the document.
	const replaced = `{"Version":"2012-10-17","Statement":[{"Effect":"Deny","Action":"s3:*","Resource":"arn:aws:s3:::bucket+name/*"}]}`

	if _, err := client.PutGroupPolicy(ctx, &iam.PutGroupPolicyInput{
		GroupName: aws.String(groupName), PolicyName: aws.String(policyName), PolicyDocument: aws.String(replaced),
	}); err != nil {
		t.Fatal(err)
	}

	got, err := client.GetGroupPolicy(ctx, &iam.GetGroupPolicyInput{GroupName: aws.String(groupName), PolicyName: aws.String(policyName)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_get", got)

	// IAM URL-encodes the document; decoding it must give back what was put.
	decoded, err := url.QueryUnescape(aws.ToString(got.PolicyDocument))
	if err != nil || decoded != replaced {
		t.Errorf("decoded PolicyDocument: got %q (err %v), want %q", decoded, err, replaced)
	}

	listed, err := client.ListGroupPolicies(ctx, &iam.ListGroupPoliciesInput{GroupName: aws.String(groupName)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_list", listed)

	errs := map[string]*iamError{}

	_, err = client.DeleteGroup(ctx, &iam.DeleteGroupInput{GroupName: aws.String(groupName)})
	errs["delete_group_with_inline_policy"] = iamErrorOf(t, err)

	_, err = client.GetGroupPolicy(ctx, &iam.GetGroupPolicyInput{GroupName: aws.String(groupName), PolicyName: aws.String("iam-grp-inline-missing")})
	errs["get_missing_policy"] = iamErrorOf(t, err)

	_, err = client.GetGroupPolicy(ctx, &iam.GetGroupPolicyInput{GroupName: aws.String("iam-grp-inline-missing"), PolicyName: aws.String(policyName)})
	errs["get_missing_group"] = iamErrorOf(t, err)

	_, err = client.PutGroupPolicy(ctx, &iam.PutGroupPolicyInput{
		GroupName: aws.String(groupName), PolicyName: aws.String(policyName), PolicyDocument: aws.String("not json"),
	})
	errs["put_malformed_document"] = iamErrorOf(t, err)

	_, err = client.PutGroupPolicy(ctx, &iam.PutGroupPolicyInput{
		GroupName: aws.String("iam-grp-inline-missing"), PolicyName: aws.String(policyName), PolicyDocument: aws.String(iamS3ReadPolicy),
	})
	errs["put_missing_group"] = iamErrorOf(t, err)

	_, err = client.ListGroupPolicies(ctx, &iam.ListGroupPoliciesInput{GroupName: aws.String("iam-grp-inline-missing")})
	errs["list_missing_group"] = iamErrorOf(t, err)

	if _, err := client.DeleteGroupPolicy(ctx, &iam.DeleteGroupPolicyInput{GroupName: aws.String(groupName), PolicyName: aws.String(policyName)}); err != nil {
		t.Fatal(err)
	}

	_, err = client.DeleteGroupPolicy(ctx, &iam.DeleteGroupPolicyInput{GroupName: aws.String(groupName), PolicyName: aws.String(policyName)})
	errs["delete_missing_policy"] = iamErrorOf(t, err)

	golden.New(t).Assert(t.Name()+"_errors", errs)

	after, err := client.ListGroupPolicies(ctx, &iam.ListGroupPoliciesInput{GroupName: aws.String(groupName)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_list_after_delete", after)
}
