//go:build integration

package integration

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/iam"
	"github.com/aws/aws-sdk-go-v2/service/iam/types"
	"github.com/sivchari/golden"
)

// TestIAM_InvalidInput sends each rule on request members once, through one of
// the operations that applies it.
func TestIAM_InvalidInput(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()
	refused := iamRefusals{}
	user := aws.String("iam-input-user")

	createIAMTestUser(t, client, *user)

	arn := aws.String(createIAMTestPolicy(t, client, "iam-input-policy", "/"))
	spaced, long, slashless, ok := aws.String("bad name!"), aws.String(strings.Repeat("a", 129)), aws.String("no-slash"), aws.String("ok")
	doc, broken := aws.String(iamS3ReadPolicy), aws.String("not json")

	_, err := client.CreateGroup(ctx, &iam.CreateGroupInput{GroupName: spaced})
	refused.add(t, "group_name", err)
	_, err = client.CreateGroup(ctx, &iam.CreateGroupInput{GroupName: long})
	refused.add(t, "long_group_name", err)
	_, err = client.CreateGroup(ctx, &iam.CreateGroupInput{GroupName: ok, Path: slashless})
	refused.add(t, "group_path", err)
	_, err = client.UpdateUser(ctx, &iam.UpdateUserInput{UserName: user, NewUserName: spaced})
	refused.add(t, "new_user_name", err)
	_, err = client.UpdateUser(ctx, &iam.UpdateUserInput{UserName: user, NewPath: slashless})
	refused.add(t, "new_path", err)
	_, err = client.PutUserPolicy(ctx, &iam.PutUserPolicyInput{UserName: user, PolicyName: spaced, PolicyDocument: doc})
	refused.add(t, "policy_name", err)

	for name, document := range map[string]string{"not_json": "not json", "array": "[]", "no_statement": `{"Version":"2012-10-17"}`} {
		_, err = client.PutUserPolicy(ctx, &iam.PutUserPolicyInput{UserName: user, PolicyName: ok, PolicyDocument: &document})
		refused.add(t, "user_document_"+name, err)
	}

	_, err = client.PutGroupPolicy(ctx, &iam.PutGroupPolicyInput{GroupName: ok, PolicyName: ok, PolicyDocument: broken})
	refused.add(t, "group_document", err)
	_, err = client.CreatePolicyVersion(ctx, &iam.CreatePolicyVersionInput{PolicyArn: arn, PolicyDocument: broken})
	refused.add(t, "version_document", err)
	_, err = client.GetPolicyVersion(ctx, &iam.GetPolicyVersionInput{PolicyArn: arn, VersionId: aws.String("one")})
	refused.add(t, "version_id", err)
	_, err = client.AttachGroupPolicy(ctx, &iam.AttachGroupPolicyInput{GroupName: ok, PolicyArn: aws.String("not-an-arn-at-all-1234")})
	refused.add(t, "policy_arn", err)
	_, err = client.UpdateAccessKey(ctx, &iam.UpdateAccessKeyInput{UserName: user, AccessKeyId: aws.String("short"), Status: types.StatusTypeActive})
	refused.add(t, "short_access_key_id", err)
	_, err = client.UpdateAccessKey(ctx, &iam.UpdateAccessKeyInput{UserName: user, AccessKeyId: aws.String("AKIAUNKNOWNKEY000000"), Status: "Disabled"})
	refused.add(t, "access_key_status", err)

	_, err = client.ListUsers(ctx, &iam.ListUsersInput{PathPrefix: slashless})
	refused.add(t, "users_path_prefix", err)
	_, err = client.ListRoles(ctx, &iam.ListRolesInput{PathPrefix: slashless})
	refused.add(t, "roles_path_prefix", err)
	_, err = client.ListPolicies(ctx, &iam.ListPoliciesInput{PathPrefix: slashless})
	refused.add(t, "policies_path_prefix", err)
	_, err = client.ListInstanceProfiles(ctx, &iam.ListInstanceProfilesInput{PathPrefix: slashless})
	refused.add(t, "instance_profiles_path_prefix", err)
	_, err = client.ListGroups(ctx, &iam.ListGroupsInput{PathPrefix: slashless})
	refused.add(t, "groups_path_prefix", err)
	_, err = client.ListAttachedUserPolicies(ctx, &iam.ListAttachedUserPoliciesInput{UserName: user, PathPrefix: slashless})
	refused.add(t, "attached_path_prefix", err)

	golden.New(t).Assert(t.Name(), refused)
}

// postIAM sends a Query request the SDK cannot build and returns the status and
// body.
func postIAM(t *testing.T, header http.Header, form url.Values) (int, string) {
	t.Helper()

	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, testEndpoint()+"/", strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatal(err)
	}

	req.Header = header
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}

	return resp.StatusCode, string(body)
}

// TestIAM_UnsignedRequest covers a request without a signature, which reaches
// IAM through the shared Query dispatcher as JSON: a name of digits must stay
// text and a boolean must still be read.
func TestIAM_UnsignedRequest(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()
	// An integer the dispatcher sends on as a number, and one that a float64
	// cannot hold.
	name := "1234567890123456789"
	arn := aws.String(createIAMTestPolicy(t, client, "iam-unsigned-policy", "/"))
	header := func() http.Header { return http.Header{"User-Agent": {"api/iam#1.0.0"}} }

	t.Cleanup(func() {
		_, _ = client.DeleteGroup(context.Background(), &iam.DeleteGroupInput{GroupName: &name})
	})

	for _, form := range []url.Values{
		{"Action": {"CreateGroup"}, "GroupName": {name}, "Path": {"/unsigned/"}},
		{"Action": {"CreatePolicyVersion"}, "PolicyArn": {*arn}, "PolicyDocument": {iamS3ReadPolicy}, "SetAsDefault": {"true"}},
	} {
		if status, body := postIAM(t, header(), form); status != http.StatusOK {
			t.Fatalf("%s: %d %s", form.Get("Action"), status, body)
		}
	}

	group := iamOK[*iam.GetGroupOutput](t)(client.GetGroup(ctx, &iam.GetGroupInput{GroupName: &name}))
	if got := aws.ToString(group.Group.Path); got != "/unsigned/" {
		t.Errorf("path = %q", got)
	}

	if got := aws.ToString(group.Group.GroupName); got != name {
		t.Errorf("name = %q, want %s", got, name)
	}

	policy := iamOK[*iam.GetPolicyOutput](t)(client.GetPolicy(ctx, &iam.GetPolicyInput{PolicyArn: arn}))
	if got := aws.ToString(policy.Policy.DefaultVersionId); got != "v2" {
		t.Errorf("default version = %s, want v2", got)
	}

	// A signed request for an action IAM does not have is refused, not ignored.
	signed := http.Header{"Authorization": {"AWS4-HMAC-SHA256 Credential=test/20260101/us-east-1/iam/aws4_request, SignedHeaders=host, Signature=0"}}
	status, body := postIAM(t, signed, url.Values{"Action": {"NoSuchAction"}})

	if status != http.StatusBadRequest || !strings.Contains(body, "<Code>InvalidAction</Code>") {
		t.Errorf("unknown action: %d %s", status, body)
	}
}
