//go:build integration

package integration

import (
	"context"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/iam"
	"github.com/sivchari/golden"
)

// IAM caps the aggregate size of the inline policies of one entity, counted in
// characters without white space: 2,048 for a user, 5,120 for a group and
// 10,240 for a role.
const (
	iamGroupInlinePolicyQuota = 5120
	iamRoleInlinePolicyQuota  = 10240
)

const (
	iamQuotaPolicyPrefix = `{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Action":"s3:GetObject","Resource":"arn:aws:s3:::`
	iamQuotaPolicySuffix = `"}]}`
)

// iamPolicyOfSize returns a valid policy document of exactly size characters
// once white space is ignored.
func iamPolicyOfSize(t *testing.T, size int) string {
	t.Helper()

	fixed := len(iamQuotaPolicyPrefix) + len(iamQuotaPolicySuffix)
	if size < fixed {
		t.Fatalf("a policy needs at least %d characters, asked for %d", fixed, size)
	}

	return iamQuotaPolicyPrefix + strings.Repeat("a", size-fixed) + iamQuotaPolicySuffix
}

// assertIAMInlinePolicyQuota drives put against an entity that has no inline
// policies and records what IAM answers at, and just over, the quota.
func assertIAMInlinePolicyQuota(t *testing.T, quota int, put func(name, document string) error) {
	t.Helper()

	const smallSize = 200

	// White space is not counted, so a document far longer than the quota in
	// raw characters is still accepted.
	padded := iamPolicyOfSize(t, smallSize) + strings.Repeat(" \n", quota)
	if err := put("padded", padded); err != nil {
		t.Fatalf("white space must not count against the quota: %v", err)
	}

	// Exactly at the quota across two policies.
	big := iamPolicyOfSize(t, quota-smallSize)
	if err := put("big", big); err != nil {
		t.Fatalf("a policy that fills the quota must be accepted: %v", err)
	}

	// Putting a name again replaces the policy: only the new size counts.
	if err := put("big", big); err != nil {
		t.Fatalf("replacing a policy must not count its old size: %v", err)
	}

	if err := put("padded", iamPolicyOfSize(t, smallSize)); err != nil {
		t.Fatalf("replacing a policy with one of the same size must be accepted: %v", err)
	}

	assertIAMErrors(t, map[string]func() error{
		"new_policy_over_quota": func() error {
			return put("extra", iamPolicyOfSize(t, smallSize))
		},
		"replace_grows_over_quota": func() error {
			return put("padded", iamPolicyOfSize(t, smallSize+1))
		},
		"single_policy_over_quota": func() error {
			return put("big", iamPolicyOfSize(t, quota+1))
		},
	})
}

func TestIAM_RoleInlinePolicyQuota(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()

	const roleName = "iam-role-quota-role"

	if _, err := client.CreateRole(ctx, &iam.CreateRoleInput{
		RoleName:                 aws.String(roleName),
		AssumeRolePolicyDocument: aws.String(`{"Version":"2012-10-17","Statement":[]}`),
	}); err != nil {
		t.Fatalf("failed to create role: %v", err)
	}

	t.Cleanup(func() {
		bg := context.Background()
		for _, name := range []string{"padded", "big", "extra"} {
			_, _ = client.DeleteRolePolicy(bg, &iam.DeleteRolePolicyInput{RoleName: aws.String(roleName), PolicyName: aws.String(name)})
		}

		_, _ = client.DeleteRole(bg, &iam.DeleteRoleInput{RoleName: aws.String(roleName)})
	})

	assertIAMInlinePolicyQuota(t, iamRoleInlinePolicyQuota, func(name, document string) error {
		_, err := client.PutRolePolicy(ctx, &iam.PutRolePolicyInput{
			RoleName: aws.String(roleName), PolicyName: aws.String(name), PolicyDocument: aws.String(document),
		})

		return err
	})

	list, err := client.ListRolePolicies(ctx, &iam.ListRolePoliciesInput{RoleName: aws.String(roleName)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_list", list)
}

func TestIAM_GroupInlinePolicyQuota(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()

	const groupName = "iam-grp-quota-group"

	createIAMTestGroup(t, client, groupName, "")

	t.Cleanup(func() {
		bg := context.Background()
		for _, name := range []string{"padded", "big", "extra"} {
			_, _ = client.DeleteGroupPolicy(bg, &iam.DeleteGroupPolicyInput{GroupName: aws.String(groupName), PolicyName: aws.String(name)})
		}
	})

	assertIAMInlinePolicyQuota(t, iamGroupInlinePolicyQuota, func(name, document string) error {
		_, err := client.PutGroupPolicy(ctx, &iam.PutGroupPolicyInput{
			GroupName: aws.String(groupName), PolicyName: aws.String(name), PolicyDocument: aws.String(document),
		})

		return err
	})

	list, err := client.ListGroupPolicies(ctx, &iam.ListGroupPoliciesInput{GroupName: aws.String(groupName)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_list", list)
}
