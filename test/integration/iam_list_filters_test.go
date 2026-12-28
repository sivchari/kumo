//go:build integration

package integration

import (
	"context"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/iam"
	"github.com/aws/aws-sdk-go-v2/service/iam/types"
	"github.com/sivchari/golden"
)

// kumo holds no AWS managed policies, so only the AWS scope leaves a customer
// policy out.
func TestIAM_ListPolicies_Scope(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()

	const path = "/zz-scope/"

	created, err := client.CreatePolicy(ctx, &iam.CreatePolicyInput{
		PolicyName:     aws.String("zz-scope-policy"),
		Path:           aws.String(path),
		PolicyDocument: aws.String(`{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Action":"s3:GetObject","Resource":"*"}]}`),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeletePolicy(context.Background(), &iam.DeletePolicyInput{PolicyArn: created.Policy.Arn})
	})

	listed := map[string][]string{}

	for _, scope := range []types.PolicyScopeType{"", types.PolicyScopeTypeAll, types.PolicyScopeTypeLocal, types.PolicyScopeTypeAws} {
		out, err := client.ListPolicies(ctx, &iam.ListPoliciesInput{PathPrefix: aws.String(path), Scope: scope})
		if err != nil {
			t.Fatal(err)
		}

		names := []string{}
		for _, policy := range out.Policies {
			names = append(names, aws.ToString(policy.PolicyName))
		}

		listed["scope "+string(scope)] = names
	}

	_, invalid := client.ListPolicies(ctx, &iam.ListPoliciesInput{Scope: "Customer"})

	golden.New(t).Assert(t.Name(), map[string]any{"listed": listed, "refusal": apiErrorOf(t, invalid)})
}

func TestIAM_List_InvalidPathPrefix(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()
	prefix := aws.String("no-slash")

	_, users := client.ListUsers(ctx, &iam.ListUsersInput{PathPrefix: prefix})
	_, roles := client.ListRoles(ctx, &iam.ListRolesInput{PathPrefix: prefix})
	_, policies := client.ListPolicies(ctx, &iam.ListPoliciesInput{PathPrefix: prefix})
	_, profiles := client.ListInstanceProfiles(ctx, &iam.ListInstanceProfilesInput{PathPrefix: prefix})

	golden.New(t).Assert(t.Name(), map[string]any{
		"ListUsers":            apiErrorOf(t, users),
		"ListRoles":            apiErrorOf(t, roles),
		"ListPolicies":         apiErrorOf(t, policies),
		"ListInstanceProfiles": apiErrorOf(t, profiles),
	})
}
