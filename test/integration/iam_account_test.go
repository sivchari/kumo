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

// TestIAM_AccountAlias sets, replaces and removes the alias of the account.
func TestIAM_AccountAlias(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()
	first, second := aws.String("iam-alias-first"), aws.String("iam-alias-second")
	refused := iamRefusals{}

	t.Cleanup(func() {
		for _, alias := range []*string{first, second} {
			_, _ = client.DeleteAccountAlias(context.Background(), &iam.DeleteAccountAliasInput{AccountAlias: alias})
		}
	})

	list := func() *iam.ListAccountAliasesOutput {
		return iamOK[*iam.ListAccountAliasesOutput](t)(client.ListAccountAliases(ctx, &iam.ListAccountAliasesInput{}))
	}

	iamOK[*iam.CreateAccountAliasOutput](t)(client.CreateAccountAlias(ctx, &iam.CreateAccountAliasInput{AccountAlias: first}))
	golden.New(t, iamIgnore).Assert(t.Name()+"_created", list())

	iamOK[*iam.CreateAccountAliasOutput](t)(client.CreateAccountAlias(ctx, &iam.CreateAccountAliasInput{AccountAlias: second}))
	golden.New(t, iamIgnore).Assert(t.Name()+"_replaced", list())

	_, err := client.CreateAccountAlias(ctx, &iam.CreateAccountAliasInput{AccountAlias: second})
	refused.add(t, "same_alias", err)
	_, err = client.CreateAccountAlias(ctx, &iam.CreateAccountAliasInput{AccountAlias: aws.String("iam--alias")})
	refused.add(t, "double_dash", err)
	_, err = client.DeleteAccountAlias(ctx, &iam.DeleteAccountAliasInput{AccountAlias: first})
	refused.add(t, "not_the_alias", err)
	golden.New(t).Assert(t.Name()+"_refused", refused)

	iamOK[*iam.DeleteAccountAliasOutput](t)(client.DeleteAccountAlias(ctx, &iam.DeleteAccountAliasInput{AccountAlias: second}))

	if got := list().AccountAliases; len(got) != 0 {
		t.Errorf("aliases = %v after deleting it", got)
	}
}

// TestIAM_GetAccountSummary counts what the account holds, next to its quotas.
func TestIAM_GetAccountSummary(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()

	summary := func() map[string]int32 {
		return iamOK[*iam.GetAccountSummaryOutput](t)(client.GetAccountSummary(ctx, &iam.GetAccountSummaryInput{})).SummaryMap
	}

	// The server is shared, so counts are compared with those before.
	before := summary()

	createIAMTestUser(t, client, "iam-summary-user")
	createIAMTestPolicy(t, client, "iam-summary-policy", "/")

	after := summary()

	for _, key := range []string{"Users", "Policies", "PolicyVersionsInUse"} {
		if got := after[key] - before[key]; got != 1 {
			t.Errorf("%s grew by %d, want 1", key, got)
		}
	}

	// The quotas kumo enforces are the ones it reports.
	for key, want := range map[string]int32{
		"GroupsPerUserQuota":           10,
		"AttachedPoliciesPerRoleQuota": 20,
		"VersionsPerPolicyQuota":       5,
		"PolicySizeQuota":              6144,
		"AccessKeysPerUserQuota":       2,
		"UsersQuota":                   5000,
	} {
		if got := after[key]; got != want {
			t.Errorf("%s = %d, want %d", key, got, want)
		}
	}
}

// TestIAM_UpdateRoleDescription sets and clears the description of a role.
func TestIAM_UpdateRoleDescription(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()
	role := aws.String("iam-description-role")
	refused := iamRefusals{}

	t.Cleanup(func() {
		_, _ = client.DeleteRole(context.Background(), &iam.DeleteRoleInput{RoleName: role})
	})

	iamOK[*iam.CreateRoleOutput](t)(client.CreateRole(ctx, &iam.CreateRoleInput{
		RoleName: role, AssumeRolePolicyDocument: aws.String(iamTrustPolicy), Description: aws.String("old"),
	}))

	for _, description := range []string{"new", ""} {
		updated := iamOK[*iam.UpdateRoleDescriptionOutput](t)(client.UpdateRoleDescription(ctx, &iam.UpdateRoleDescriptionInput{
			RoleName: role, Description: aws.String(description),
		}))
		got := iamOK[*iam.GetRoleOutput](t)(client.GetRole(ctx, &iam.GetRoleInput{RoleName: role}))

		if aws.ToString(updated.Role.Description) != description || aws.ToString(got.Role.Description) != description {
			t.Errorf("description = %q, then %q; want %q", aws.ToString(updated.Role.Description), aws.ToString(got.Role.Description), description)
		}
	}

	_, err := client.UpdateRoleDescription(ctx, &iam.UpdateRoleDescriptionInput{
		RoleName: aws.String(iamMissing), Description: aws.String("new"),
	})
	refused.add(t, "missing_role", err)
	golden.New(t).Assert(t.Name()+"_refused", refused)
}

// TestIAM_ServiceLinkedRole creates the roles of services, which only their
// service may change, and deletes one through its deletion task.
func TestIAM_ServiceLinkedRole(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()
	refused := iamRefusals{}
	ecs, suffixed := aws.String("AWSServiceRoleForECS"), aws.String("AWSServiceRoleForAutoScaling_iam")
	unlisted, plain := aws.String("AWSServiceRoleForIamSlrTest"), aws.String("iam-slr-plain")

	t.Cleanup(func() {
		bg := context.Background()
		for _, role := range []*string{ecs, suffixed, unlisted} {
			_, _ = client.DeleteServiceLinkedRole(bg, &iam.DeleteServiceLinkedRoleInput{RoleName: role})
		}

		_, _ = client.DeleteRole(bg, &iam.DeleteRoleInput{RoleName: plain})
	})

	create := func(service, suffix string) (*iam.CreateServiceLinkedRoleOutput, error) {
		input := &iam.CreateServiceLinkedRoleInput{AWSServiceName: aws.String(service)}
		if suffix != "" {
			input.CustomSuffix = aws.String(suffix)
		}

		return client.CreateServiceLinkedRole(ctx, input)
	}

	var roles []*types.Role
	for _, args := range [][2]string{
		{"ecs.amazonaws.com", ""},
		{"autoscaling.amazonaws.com", "iam"},
		{"iam-slr.test.amazonaws.com", ""},
	} {
		roles = append(roles, iamOK[*iam.CreateServiceLinkedRoleOutput](t)(create(args[0], args[1])).Role)
	}

	golden.New(t, iamIgnore).Assert(t.Name()+"_created", roles)

	_, err := create("ecs.amazonaws.com", "")
	refused.add(t, "taken", err)
	_, err = create("ecs.example.com", "")
	refused.add(t, "not_a_service", err)
	_, err = client.DeleteRole(ctx, &iam.DeleteRoleInput{RoleName: ecs})
	refused.add(t, "delete_role", err)
	_, err = client.AttachRolePolicy(ctx, &iam.AttachRolePolicyInput{
		RoleName: ecs, PolicyArn: aws.String("arn:aws:iam::aws:policy/ReadOnlyAccess"),
	})
	refused.add(t, "attach_policy", err)
	_, err = client.PutRolePolicy(ctx, &iam.PutRolePolicyInput{
		RoleName: ecs, PolicyName: aws.String("inline"), PolicyDocument: aws.String(iamS3ReadPolicy),
	})
	refused.add(t, "put_policy", err)
	_, err = client.UpdateAssumeRolePolicy(ctx, &iam.UpdateAssumeRolePolicyInput{RoleName: ecs, PolicyDocument: aws.String(iamTrustPolicy)})
	refused.add(t, "update_trust", err)

	// Terraform changes the description of a service-linked role.
	iamOK[*iam.UpdateRoleOutput](t)(client.UpdateRole(ctx, &iam.UpdateRoleInput{RoleName: ecs, Description: aws.String("changed")}))

	iamOK[*iam.CreateRoleOutput](t)(client.CreateRole(ctx, &iam.CreateRoleInput{RoleName: plain, AssumeRolePolicyDocument: aws.String(iamTrustPolicy)}))
	_, err = client.DeleteServiceLinkedRole(ctx, &iam.DeleteServiceLinkedRoleInput{RoleName: plain})
	refused.add(t, "not_service_linked", err)

	task := iamOK[*iam.DeleteServiceLinkedRoleOutput](t)(client.DeleteServiceLinkedRole(ctx, &iam.DeleteServiceLinkedRoleInput{RoleName: ecs})).DeletionTaskId
	if got := aws.ToString(task); !strings.HasPrefix(got, "task/aws-service-role/ecs.amazonaws.com/AWSServiceRoleForECS/") {
		t.Errorf("DeletionTaskId = %q", got)
	}

	status := iamOK[*iam.GetServiceLinkedRoleDeletionStatusOutput](t)(client.GetServiceLinkedRoleDeletionStatus(ctx, &iam.GetServiceLinkedRoleDeletionStatusInput{DeletionTaskId: task}))
	if status.Status != types.DeletionTaskStatusTypeSucceeded {
		t.Errorf("Status = %q, want SUCCEEDED", status.Status)
	}

	_, err = client.GetRole(ctx, &iam.GetRoleInput{RoleName: ecs})
	refused.add(t, "deleted_role", err)
	_, err = client.GetServiceLinkedRoleDeletionStatus(ctx, &iam.GetServiceLinkedRoleDeletionStatusInput{
		DeletionTaskId: aws.String("task/aws-service-role/ecs.amazonaws.com/AWSServiceRoleForECS/missing"),
	})
	refused.add(t, "unknown_task", err)
	golden.New(t).Assert(t.Name()+"_refused", refused)
}

// iamSAMLMetadata returns SAML metadata long enough for IAM, with the given
// attributes on its root element.
func iamSAMLMetadata(attributes string) string {
	return `<?xml version="1.0"?><md:EntityDescriptor xmlns:md="urn:oasis:names:tc:SAML:2.0:metadata" entityID="https://idp.example.com"` +
		attributes + `><!-- ` + strings.Repeat("x", 1000) + ` --></md:EntityDescriptor>`
}

// TestIAM_SAMLProvider registers a provider, reads it back, replaces its
// metadata and deletes it.
func TestIAM_SAMLProvider(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()
	name := aws.String("iam-saml-provider")
	refused := iamRefusals{}
	expiring := iamSAMLMetadata(` validUntil="2040-01-02T03:04:05Z"`)
	input := &iam.CreateSAMLProviderInput{
		Name: name, SAMLMetadataDocument: aws.String(expiring), Tags: []types.Tag{{Key: aws.String("team"), Value: aws.String("iam")}},
	}

	arn := iamOK[*iam.CreateSAMLProviderOutput](t)(client.CreateSAMLProvider(ctx, input)).SAMLProviderArn

	t.Cleanup(func() {
		_, _ = client.DeleteSAMLProvider(context.Background(), &iam.DeleteSAMLProviderInput{SAMLProviderArn: arn})
	})

	get := func() *iam.GetSAMLProviderOutput {
		return iamOK[*iam.GetSAMLProviderOutput](t)(client.GetSAMLProvider(ctx, &iam.GetSAMLProviderInput{SAMLProviderArn: arn}))
	}
	created := get()
	if aws.ToString(created.SAMLMetadataDocument) != expiring || len(aws.ToString(created.SAMLProviderUUID)) < 22 {
		t.Errorf("document or UUID differ: UUID %q", aws.ToString(created.SAMLProviderUUID))
	}

	// The document is compared above; the golden would only repeat its filler.
	created.SAMLMetadataDocument = nil
	golden.New(t, golden.WithIgnoreFields("ResultMetadata", "CreateDate", "SAMLProviderUUID")).Assert(t.Name()+"_get", created)

	iamOK[*iam.TagSAMLProviderOutput](t)(client.TagSAMLProvider(ctx, &iam.TagSAMLProviderInput{
		SAMLProviderArn: arn, Tags: []types.Tag{{Key: aws.String("env"), Value: aws.String("test")}},
	}))
	iamOK[*iam.UntagSAMLProviderOutput](t)(client.UntagSAMLProvider(ctx, &iam.UntagSAMLProviderInput{SAMLProviderArn: arn, TagKeys: []string{"team"}}))

	tags := iamOK[*iam.ListSAMLProviderTagsOutput](t)(client.ListSAMLProviderTags(ctx, &iam.ListSAMLProviderTagsInput{SAMLProviderArn: arn}))
	golden.New(t, iamIgnore).Assert(t.Name()+"_tags", tags)

	listed := iamOK[*iam.ListSAMLProvidersOutput](t)(client.ListSAMLProviders(ctx, &iam.ListSAMLProvidersInput{}))
	golden.New(t, iamIgnore).Assert(t.Name()+"_list", listed)

	lasting := iamSAMLMetadata("")
	iamOK[*iam.UpdateSAMLProviderOutput](t)(client.UpdateSAMLProvider(ctx, &iam.UpdateSAMLProviderInput{
		SAMLProviderArn: arn, SAMLMetadataDocument: aws.String(lasting),
	}))

	if got := get(); aws.ToString(got.SAMLMetadataDocument) != lasting || got.ValidUntil != nil {
		t.Errorf("after an update: ValidUntil %v", got.ValidUntil)
	}

	_, err := client.CreateSAMLProvider(ctx, input)
	refused.add(t, "same_name", err)
	_, err = client.CreateSAMLProvider(ctx, &iam.CreateSAMLProviderInput{
		Name: aws.String("iam-saml-other"), SAMLMetadataDocument: aws.String("<html>" + strings.Repeat("x", 1000) + "</html>"),
	})
	refused.add(t, "not_metadata", err)

	iamOK[*iam.DeleteSAMLProviderOutput](t)(client.DeleteSAMLProvider(ctx, &iam.DeleteSAMLProviderInput{SAMLProviderArn: arn}))

	_, err = client.GetSAMLProvider(ctx, &iam.GetSAMLProviderInput{SAMLProviderArn: arn})
	refused.add(t, "deleted", err)
	golden.New(t).Assert(t.Name()+"_refused", refused)
}
