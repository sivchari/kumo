//go:build integration

package integration

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/iam"
	"github.com/aws/aws-sdk-go-v2/service/iam/types"
	"github.com/sivchari/golden"
)

// iamEntity is a user, group or role seen through the policy operations all
// three have.
type iamEntity struct {
	kind   string
	put    func(name, document string) error
	get    func(name string) (any, error)
	list   func() ([]string, error)
	remove func(name string) error
	attach func(arn string) error
	detach func(arn string) error
	// attached returns the names of the attached policies under pathPrefix.
	attached func(pathPrefix *string) ([]string, error)
	destroy  func() error
}

func attachedNames(policies []types.AttachedPolicy) []string {
	names := make([]string, 0, len(policies))
	for _, p := range policies {
		names = append(names, aws.ToString(p.PolicyName))
	}

	return names
}

// newIAMEntities creates one user, group and role named after prefix and
// removes them, with their policies, when the test ends.
func newIAMEntities(t *testing.T, client *iam.Client, prefix string) []iamEntity {
	t.Helper()

	ctx := t.Context()
	name := aws.String(prefix + "-entity")

	createIAMTestUser(t, client, *name)
	iamOK[*iam.CreateGroupOutput](t)(client.CreateGroup(ctx, &iam.CreateGroupInput{GroupName: name}))
	iamOK[*iam.CreateRoleOutput](t)(client.CreateRole(ctx, &iam.CreateRoleInput{RoleName: name, AssumeRolePolicyDocument: aws.String(iamTrustPolicy)}))

	entities := []iamEntity{iamUserEntity(t, client, name), iamGroupEntity(t, client, name), iamRoleEntity(t, client, name)}

	t.Cleanup(func() {
		for _, e := range entities[1:] {
			if names, err := e.list(); err == nil {
				for _, n := range names {
					_ = e.remove(n)
				}
			}

			bg := context.Background()
			if policies, err := client.ListPolicies(bg, &iam.ListPoliciesInput{OnlyAttached: true}); err == nil {
				for _, p := range policies.Policies {
					_, _ = client.DetachGroupPolicy(bg, &iam.DetachGroupPolicyInput{GroupName: name, PolicyArn: p.Arn})
					_, _ = client.DetachRolePolicy(bg, &iam.DetachRolePolicyInput{RoleName: name, PolicyArn: p.Arn})
				}
			}
		}

		_, _ = client.DeleteGroup(context.Background(), &iam.DeleteGroupInput{GroupName: name})
		_, _ = client.DeleteRole(context.Background(), &iam.DeleteRoleInput{RoleName: name})
	})

	return entities
}

func iamUserEntity(t *testing.T, client *iam.Client, name *string) iamEntity {
	ctx := context.WithoutCancel(t.Context())

	return iamEntity{
		kind: "user",
		put: func(policy, document string) error {
			_, err := client.PutUserPolicy(ctx, &iam.PutUserPolicyInput{UserName: name, PolicyName: &policy, PolicyDocument: &document})

			return err
		},
		get: func(policy string) (any, error) {
			return client.GetUserPolicy(ctx, &iam.GetUserPolicyInput{UserName: name, PolicyName: &policy})
		},
		list: func() ([]string, error) {
			out, err := client.ListUserPolicies(ctx, &iam.ListUserPoliciesInput{UserName: name})
			if err != nil {
				return nil, err
			}

			return out.PolicyNames, nil
		},
		remove: func(policy string) error {
			_, err := client.DeleteUserPolicy(ctx, &iam.DeleteUserPolicyInput{UserName: name, PolicyName: &policy})

			return err
		},
		attach: func(arn string) error {
			_, err := client.AttachUserPolicy(ctx, &iam.AttachUserPolicyInput{UserName: name, PolicyArn: &arn})

			return err
		},
		detach: func(arn string) error {
			_, err := client.DetachUserPolicy(ctx, &iam.DetachUserPolicyInput{UserName: name, PolicyArn: &arn})

			return err
		},
		attached: func(prefix *string) ([]string, error) {
			out, err := client.ListAttachedUserPolicies(ctx, &iam.ListAttachedUserPoliciesInput{UserName: name, PathPrefix: prefix})
			if err != nil {
				return nil, err
			}

			return attachedNames(out.AttachedPolicies), nil
		},
		destroy: func() error {
			_, err := client.DeleteUser(ctx, &iam.DeleteUserInput{UserName: name})

			return err
		},
	}
}

func iamGroupEntity(t *testing.T, client *iam.Client, name *string) iamEntity {
	ctx := context.WithoutCancel(t.Context())

	return iamEntity{
		kind: "group",
		put: func(policy, document string) error {
			_, err := client.PutGroupPolicy(ctx, &iam.PutGroupPolicyInput{GroupName: name, PolicyName: &policy, PolicyDocument: &document})

			return err
		},
		get: func(policy string) (any, error) {
			return client.GetGroupPolicy(ctx, &iam.GetGroupPolicyInput{GroupName: name, PolicyName: &policy})
		},
		list: func() ([]string, error) {
			out, err := client.ListGroupPolicies(ctx, &iam.ListGroupPoliciesInput{GroupName: name})
			if err != nil {
				return nil, err
			}

			return out.PolicyNames, nil
		},
		remove: func(policy string) error {
			_, err := client.DeleteGroupPolicy(ctx, &iam.DeleteGroupPolicyInput{GroupName: name, PolicyName: &policy})

			return err
		},
		attach: func(arn string) error {
			_, err := client.AttachGroupPolicy(ctx, &iam.AttachGroupPolicyInput{GroupName: name, PolicyArn: &arn})

			return err
		},
		detach: func(arn string) error {
			_, err := client.DetachGroupPolicy(ctx, &iam.DetachGroupPolicyInput{GroupName: name, PolicyArn: &arn})

			return err
		},
		attached: func(prefix *string) ([]string, error) {
			out, err := client.ListAttachedGroupPolicies(ctx, &iam.ListAttachedGroupPoliciesInput{GroupName: name, PathPrefix: prefix})
			if err != nil {
				return nil, err
			}

			return attachedNames(out.AttachedPolicies), nil
		},
		destroy: func() error {
			_, err := client.DeleteGroup(ctx, &iam.DeleteGroupInput{GroupName: name})

			return err
		},
	}
}

func iamRoleEntity(t *testing.T, client *iam.Client, name *string) iamEntity {
	ctx := context.WithoutCancel(t.Context())

	return iamEntity{
		kind: "role",
		put: func(policy, document string) error {
			_, err := client.PutRolePolicy(ctx, &iam.PutRolePolicyInput{RoleName: name, PolicyName: &policy, PolicyDocument: &document})

			return err
		},
		get: func(policy string) (any, error) {
			return client.GetRolePolicy(ctx, &iam.GetRolePolicyInput{RoleName: name, PolicyName: &policy})
		},
		list: func() ([]string, error) {
			out, err := client.ListRolePolicies(ctx, &iam.ListRolePoliciesInput{RoleName: name})
			if err != nil {
				return nil, err
			}

			return out.PolicyNames, nil
		},
		remove: func(policy string) error {
			_, err := client.DeleteRolePolicy(ctx, &iam.DeleteRolePolicyInput{RoleName: name, PolicyName: &policy})

			return err
		},
		attach: func(arn string) error {
			_, err := client.AttachRolePolicy(ctx, &iam.AttachRolePolicyInput{RoleName: name, PolicyArn: &arn})

			return err
		},
		detach: func(arn string) error {
			_, err := client.DetachRolePolicy(ctx, &iam.DetachRolePolicyInput{RoleName: name, PolicyArn: &arn})

			return err
		},
		attached: func(prefix *string) ([]string, error) {
			out, err := client.ListAttachedRolePolicies(ctx, &iam.ListAttachedRolePoliciesInput{RoleName: name, PathPrefix: prefix})
			if err != nil {
				return nil, err
			}

			return attachedNames(out.AttachedPolicies), nil
		},
		destroy: func() error {
			_, err := client.DeleteRole(ctx, &iam.DeleteRoleInput{RoleName: name})

			return err
		},
	}
}

// TestIAM_ManagedPolicies attaches two policies to a user, a group and a role,
// and follows the attachment count until the policies can be deleted.
func TestIAM_ManagedPolicies(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()
	start := time.Now()
	refused := iamRefusals{}

	// Created, and attached, against the order of their ARNs.
	b := createIAMTestPolicy(t, client, "iam-managed-b", "/iam-managed/")
	created := iamOK[*iam.CreatePolicyOutput](t)(client.CreatePolicy(ctx, &iam.CreatePolicyInput{
		PolicyName: aws.String("iam-managed-a"), Path: aws.String("/iam-managed/"), Description: aws.String("described"),
		PolicyDocument: aws.String(iamS3ReadPolicy), Tags: []types.Tag{{Key: aws.String("team"), Value: aws.String("a")}},
	}))
	a := aws.ToString(created.Policy.Arn)
	t.Cleanup(func() {
		_, _ = client.DeletePolicy(context.Background(), &iam.DeletePolicyInput{PolicyArn: &a})
	})
	golden.New(t, iamIgnore).Assert(t.Name()+"_create", created)
	requireIAMIdentity(t, created.Policy.PolicyId, "ANPA", created.Policy.CreateDate, start)
	requireIAMDate(t, created.Policy.UpdateDate, start)

	_, err := client.CreatePolicy(ctx, &iam.CreatePolicyInput{
		PolicyName: aws.String("iam-managed-a"), Path: aws.String("/iam-managed/"), PolicyDocument: aws.String(iamS3ReadPolicy),
	})
	refused.add(t, "create_duplicate", err)

	entities := newIAMEntities(t, client, "iam-managed")

	for _, e := range entities {
		for _, arn := range []string{b, a, a} {
			if err := e.attach(arn); err != nil {
				t.Fatalf("%s: attach %s: %v", e.kind, arn, err)
			}
		}

		for prefix, want := range map[string][]string{"/": {"iam-managed-a", "iam-managed-b"}, "/other/": {}} {
			if got, err := e.attached(&prefix); err != nil || !slices.Equal(got, want) {
				t.Errorf("%s: attached under %s = %v, %v, want %v", e.kind, prefix, got, err, want)
			}
		}

		refused.add(t, e.kind+"_attach_missing_policy", e.attach(iamMissingArn))
		refused.add(t, e.kind+"_delete_while_attached", e.destroy())
	}

	get := func() *iam.GetPolicyOutput {
		return iamOK[*iam.GetPolicyOutput](t)(client.GetPolicy(ctx, &iam.GetPolicyInput{PolicyArn: &a}))
	}

	listed := func(in *iam.ListPoliciesInput) []string {
		out := iamOK[*iam.ListPoliciesOutput](t)(client.ListPolicies(ctx, in))
		names := []string{}

		for _, p := range out.Policies {
			names = append(names, aws.ToString(p.PolicyName))
		}

		return names
	}

	golden.New(t, iamIgnore).Assert(t.Name()+"_attached", get())
	_, err = client.DeletePolicy(ctx, &iam.DeletePolicyInput{PolicyArn: &a})
	refused.add(t, "delete_attached_policy", err)

	for _, e := range entities {
		if err := e.detach(a); err != nil {
			t.Fatalf("%s: detach: %v", e.kind, err)
		}

		refused.add(t, e.kind+"_detach_twice", e.detach(a))
	}

	golden.New(t, iamIgnore).Assert(t.Name()+"_detached", get())

	under := aws.String("/iam-managed/")
	// kumo holds no AWS managed policies, so only the AWS scope leaves a
	// customer policy out.
	for name, c := range map[string]struct {
		in   *iam.ListPoliciesInput
		want []string
	}{
		"all":           {&iam.ListPoliciesInput{PathPrefix: under}, []string{"iam-managed-a", "iam-managed-b"}},
		"only attached": {&iam.ListPoliciesInput{PathPrefix: under, OnlyAttached: true}, []string{"iam-managed-b"}},
		"local":         {&iam.ListPoliciesInput{PathPrefix: under, Scope: types.PolicyScopeTypeLocal}, []string{"iam-managed-a", "iam-managed-b"}},
		"aws":           {&iam.ListPoliciesInput{PathPrefix: under, Scope: types.PolicyScopeTypeAws}, []string{}},
	} {
		if got := listed(c.in); !slices.Equal(got, c.want) {
			t.Errorf("%s: policies = %v, want %v", name, got, c.want)
		}
	}

	_, err = client.ListPolicies(ctx, &iam.ListPoliciesInput{Scope: "Customer"})
	refused.add(t, "unknown_scope", err)

	for _, e := range entities {
		if err := e.detach(b); err != nil {
			t.Fatalf("%s: detach: %v", e.kind, err)
		}
	}

	iamOK[*iam.DeletePolicyOutput](t)(client.DeletePolicy(ctx, &iam.DeletePolicyInput{PolicyArn: &a}))
	_, err = client.GetPolicy(ctx, &iam.GetPolicyInput{PolicyArn: &a})
	refused.add(t, "get_deleted", err)
	_, err = client.DeletePolicy(ctx, &iam.DeletePolicyInput{PolicyArn: &a})
	refused.add(t, "delete_deleted", err)

	golden.New(t).Assert(t.Name()+"_refused", refused)
}

// TestIAM_InlinePolicies puts, replaces, reads and deletes the inline policies
// of a user, a group and a role, and fills the quota of each.
func TestIAM_InlinePolicies(t *testing.T) {
	client := newIAMClient(t)
	// IAM caps the aggregate size of the inline policies of one entity,
	// counted in characters without white space.
	quotas := map[string]int{"user": 2048, "group": 5120, "role": 10240}
	refused := iamRefusals{}
	// sized returns a policy of exactly size characters.
	sized := func(size int) string {
		const prefix, suffix = `{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Action":"s3:GetObject","Resource":"arn:aws:s3:::`, `"}]}`

		return prefix + strings.Repeat("a", size-len(prefix)-len(suffix)) + suffix
	}

	for _, e := range newIAMEntities(t, client, "iam-inline") {
		accept := func(name, document string) {
			t.Helper()

			if err := e.put(name, document); err != nil {
				t.Fatalf("%s: put %s: %v", e.kind, name, err)
			}
		}

		accept("inline-b", iamS3ReadPolicy)
		accept("inline-a", iamS3ReadPolicy)
		accept("inline-a", iamSpacedPolicy)

		got, err := e.get("inline-a")
		if err != nil {
			t.Fatalf("%s: get: %v", e.kind, err)
		}

		golden.New(t, iamIgnore).Assert(t.Name()+"_"+e.kind, got)

		if names, err := e.list(); err != nil || !slices.Equal(names, []string{"inline-a", "inline-b"}) {
			t.Errorf("%s: policies = %v, %v", e.kind, names, err)
		}

		refused.add(t, e.kind+"_delete_with_inline_policy", e.destroy())

		for _, name := range []string{"inline-a", "inline-b"} {
			if err := e.remove(name); err != nil {
				t.Fatalf("%s: delete %s: %v", e.kind, name, err)
			}
		}

		if names, err := e.list(); err != nil || len(names) != 0 {
			t.Errorf("%s: policies after deleting = %v, %v", e.kind, names, err)
		}

		_, err = e.get("inline-a")
		refused.add(t, e.kind+"_get_missing", err)
		refused.add(t, e.kind+"_delete_missing", e.remove("inline-a"))
		refused.add(t, e.kind+"_put_malformed", e.put("bad", "not json"))

		// White space is not counted, two policies may fill the quota exactly,
		// and a replaced policy no longer counts.
		quota := quotas[e.kind]
		accept("padded", sized(200)+strings.Repeat(" \n", quota))
		accept("big", sized(quota-200))
		accept("big", sized(quota-200))
		refused.add(t, e.kind+"_over_quota", e.put("extra", sized(200)))
		refused.add(t, e.kind+"_grown_over_quota", e.put("padded", sized(201)))
	}

	golden.New(t).Assert(t.Name()+"_refused", refused)

	// Nothing is read from or written to an entity that does not exist, and an
	// empty document is no document.
	absent := aws.String(iamMissing)
	unusable := iamRefusals{}

	for _, e := range []iamEntity{iamUserEntity(t, client, absent), iamGroupEntity(t, client, absent)} {
		unusable.add(t, e.kind+"_put", e.put("inline-a", iamS3ReadPolicy))

		_, err := e.get("inline-a")
		unusable.add(t, e.kind+"_get", err)
		_, err = e.list()
		unusable.add(t, e.kind+"_list", err)
		_, err = e.attached(nil)
		unusable.add(t, e.kind+"_list_attached", err)
		unusable.add(t, e.kind+"_put_empty_document", e.put("inline-a", ""))
	}

	golden.New(t).Assert(t.Name()+"_missing", unusable)
}

// TestIAM_AWSManagedPolicies attaches AWS managed policies, which kumo holds
// no record of, to a user, a group and a role.
func TestIAM_AWSManagedPolicies(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()
	refused := iamRefusals{}

	const (
		readOnly = "arn:aws:iam::aws:policy/ReadOnlyAccess"
		lambda   = "arn:aws:iam::aws:policy/service-role/AWSLambdaBasicExecutionRole"
	)

	entities := newIAMEntities(t, client, "iam-awsmanaged")

	for _, e := range entities {
		for _, arn := range []string{readOnly, lambda, lambda} {
			if err := e.attach(arn); err != nil {
				t.Fatalf("%s: attach %s: %v", e.kind, arn, err)
			}
		}

		t.Cleanup(func() {
			_ = e.detach(readOnly)
			_ = e.detach(lambda)
		})

		attached, err := e.attached(nil)
		if err != nil {
			t.Fatal(err)
		}

		golden.New(t).Assert(t.Name()+"_"+e.kind, attached)

		under, err := e.attached(aws.String("/service-role/"))
		if err != nil || !slices.Equal(under, []string{"AWSLambdaBasicExecutionRole"}) {
			t.Errorf("%s: attached under /service-role/ = %v, %v", e.kind, under, err)
		}

		if err := e.detach(readOnly); err != nil {
			t.Fatalf("%s: detach: %v", e.kind, err)
		}

		refused.add(t, e.kind+"_detach_again", e.detach(readOnly))
		refused.add(t, e.kind+"_attach_malformed", e.attach("arn:aws:iam::aws:policy/"))
	}

	role := aws.String("iam-awsmanaged-entity")
	_, err := client.DeleteRole(ctx, &iam.DeleteRoleInput{RoleName: role})
	refused.add(t, "delete_role_with_policy", err)
	_, err = client.GetPolicy(ctx, &iam.GetPolicyInput{PolicyArn: aws.String(lambda)})
	refused.add(t, "get_policy", err)

	golden.New(t).Assert(t.Name()+"_refused", refused)
}

// TestIAM_AttachedPolicyQuotas fills the managed policy quotas of a role and of
// a user; the quota of a group is held by the group tests.
func TestIAM_AttachedPolicyQuotas(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()
	name := aws.String("iam-quota-entity")
	refused := iamRefusals{}

	createIAMTestUser(t, client, *name)
	iamOK[*iam.CreateRoleOutput](t)(client.CreateRole(ctx, &iam.CreateRoleInput{RoleName: name, AssumeRolePolicyDocument: aws.String(iamTrustPolicy)}))

	policies := make([]*string, 21)
	for i := range policies {
		policies[i] = aws.String(createIAMTestPolicy(t, client, fmt.Sprintf("iam-quota-%02d", i), "/"))
	}

	t.Cleanup(func() {
		bg := context.Background()
		for _, arn := range policies {
			_, _ = client.DetachRolePolicy(bg, &iam.DetachRolePolicyInput{RoleName: name, PolicyArn: arn})
			_, _ = client.DetachUserPolicy(bg, &iam.DetachUserPolicyInput{UserName: name, PolicyArn: arn})
		}

		_, _ = client.DeleteRole(bg, &iam.DeleteRoleInput{RoleName: name})
	})

	role := func(arn *string) error {
		_, err := client.AttachRolePolicy(ctx, &iam.AttachRolePolicyInput{RoleName: name, PolicyArn: arn})

		return err
	}
	user := func(arn *string) error {
		_, err := client.AttachUserPolicy(ctx, &iam.AttachUserPolicyInput{UserName: name, PolicyArn: arn})

		return err
	}

	for kind, quota := range map[string]struct {
		attach func(*string) error
		limit  int
	}{"role": {attach: role, limit: 20}, "user": {attach: user, limit: 10}} {
		// An attached policy may be attached again at the quota.
		for _, arn := range append(slices.Clone(policies[:quota.limit]), policies[0]) {
			if err := quota.attach(arn); err != nil {
				t.Fatalf("%s: attach %s: %v", kind, *arn, err)
			}
		}

		refused.add(t, kind+"_over_quota", quota.attach(policies[quota.limit]))
	}

	golden.New(t).Assert(t.Name()+"_refused", refused)
}

// TestIAM_PolicyDocuments sends every operation that takes a policy document
// one that IAM refuses.
func TestIAM_PolicyDocuments(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()
	role := aws.String("iam-documents-role")
	refused := iamRefusals{}

	iamOK[*iam.CreateRoleOutput](t)(client.CreateRole(ctx, &iam.CreateRoleInput{RoleName: role, AssumeRolePolicyDocument: aws.String(iamTrustPolicy)}))
	t.Cleanup(func() {
		_, _ = client.DeleteRole(context.Background(), &iam.DeleteRoleInput{RoleName: role})
	})
	arn := aws.String(createIAMTestPolicy(t, client, "iam-documents-policy", "/"))

	trust := func(name, document string) {
		_, err := client.CreateRole(ctx, &iam.CreateRoleInput{RoleName: aws.String("iam-documents-refused"), AssumeRolePolicyDocument: &document})
		refused.add(t, "create_role_"+name, err)
		_, err = client.UpdateAssumeRolePolicy(ctx, &iam.UpdateAssumeRolePolicyInput{RoleName: role, PolicyDocument: &document})
		refused.add(t, "update_trust_"+name, err)
	}
	managed := func(name, document string) {
		_, err := client.CreatePolicy(ctx, &iam.CreatePolicyInput{PolicyName: aws.String("iam-documents-refused"), PolicyDocument: &document})
		refused.add(t, "create_policy_"+name, err)
		_, err = client.CreatePolicyVersion(ctx, &iam.CreatePolicyVersionInput{PolicyArn: arn, PolicyDocument: &document})
		refused.add(t, "create_version_"+name, err)
	}
	long := strings.Repeat("a", 7000)

	trust("not_json", "not json")
	trust("identity_document", iamS3ReadPolicy)
	trust("too_long", strings.ReplaceAll(iamTrustPolicy, "a+b/c", long[:2048]))
	managed("not_json", "not json")
	managed("trust_document", iamTrustPolicy)
	managed("statement_not_object", `{"Statement":1}`)
	managed("too_long", strings.ReplaceAll(iamS3ReadPolicy, `"*"`, `"`+long+`"`))

	_, err := client.PutRolePolicy(ctx, &iam.PutRolePolicyInput{
		RoleName: role, PolicyName: aws.String("bad name!"), PolicyDocument: aws.String(iamS3ReadPolicy),
	})
	refused.add(t, "put_role_policy_name", err)

	golden.New(t).Assert(t.Name()+"_refused", refused)
}

func TestIAM_PolicyVersions(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()
	start := time.Now()
	refused := iamRefusals{}
	arn := aws.String(createIAMTestPolicy(t, client, "iam-versions", "/iam-versions/"))
	missing := aws.String(iamMissingArn)

	document := func(version string) *string {
		return aws.String(strings.ReplaceAll(iamS3ReadPolicy, "GetObject", "Get"+version))
	}
	create := func(version string, setDefault bool) *iam.CreatePolicyVersionOutput {
		return iamOK[*iam.CreatePolicyVersionOutput](t)(client.CreatePolicyVersion(ctx, &iam.CreatePolicyVersionInput{
			PolicyArn: arn, PolicyDocument: document(version), SetAsDefault: setDefault,
		}))
	}
	defaultVersion := func() string {
		out := iamOK[*iam.GetPolicyOutput](t)(client.GetPolicy(ctx, &iam.GetPolicyInput{PolicyArn: arn}))

		return aws.ToString(out.Policy.DefaultVersionId)
	}
	remove := func(version string) error {
		_, err := client.DeletePolicyVersion(ctx, &iam.DeletePolicyVersionInput{PolicyArn: arn, VersionId: &version})

		return err
	}

	// v2 does not become the default, v3 does.
	second := create("v2", false)
	golden.New(t, iamIgnore).Assert(t.Name()+"_create", second)
	requireIAMDate(t, second.PolicyVersion.CreateDate, start)

	if got := defaultVersion(); got != "v1" {
		t.Errorf("default = %s after adding v2, want v1", got)
	}

	before := time.Now()

	create("v3", true)

	updated := iamOK[*iam.GetPolicyOutput](t)(client.GetPolicy(ctx, &iam.GetPolicyInput{PolicyArn: arn}))
	if got := aws.ToString(updated.Policy.DefaultVersionId); got != "v3" || aws.ToTime(updated.Policy.UpdateDate).Before(before) {
		t.Errorf("default = %s updated at %v after v3, want v3 updated after %v", got, updated.Policy.UpdateDate, before)
	}

	list := iamOK[*iam.ListPolicyVersionsOutput](t)(client.ListPolicyVersions(ctx, &iam.ListPolicyVersionsInput{PolicyArn: arn}))
	golden.New(t, iamIgnore, golden.WithIgnoreOrder(false)).Assert(t.Name()+"_list", list)

	iamOK[*iam.SetDefaultPolicyVersionOutput](t)(client.SetDefaultPolicyVersion(ctx, &iam.SetDefaultPolicyVersionInput{
		PolicyArn: arn, VersionId: aws.String("v2"),
	}))

	got := iamOK[*iam.GetPolicyVersionOutput](t)(client.GetPolicyVersion(ctx, &iam.GetPolicyVersionInput{PolicyArn: arn, VersionId: aws.String("v2")}))
	golden.New(t, iamIgnore).Assert(t.Name()+"_get", got)

	if decoded, err := url.QueryUnescape(aws.ToString(got.PolicyVersion.Document)); err != nil || decoded != *document("v2") {
		t.Errorf("decoded document = %q, %v", decoded, err)
	}

	refused.add(t, "delete_default", remove("v2"))
	_, err := client.DeletePolicy(ctx, &iam.DeletePolicyInput{PolicyArn: arn})
	refused.add(t, "delete_policy_with_versions", err)

	// Five versions are the maximum, and an ID is never issued twice.
	create("v4", false)
	create("v5", false)
	_, err = client.CreatePolicyVersion(ctx, &iam.CreatePolicyVersionInput{PolicyArn: arn, PolicyDocument: document("v6")})
	refused.add(t, "sixth_version", err)

	for _, version := range []string{"v5", "v1", "v3", "v4"} {
		if err := remove(version); err != nil {
			t.Fatalf("delete %s: %v", version, err)
		}
	}

	for _, want := range []string{"v6", "v7", "v8", "v9"} {
		if got := aws.ToString(create(want, false).PolicyVersion.VersionId); got != want {
			t.Fatalf("version = %s, want %s", got, want)
		}
	}

	// Past v9 the versions still list newest first, page by page.
	if err := remove("v6"); err != nil {
		t.Fatal(err)
	}

	create("v10", false)

	var (
		pages  []string
		marker *string
	)

	for range 5 {
		page := iamOK[*iam.ListPolicyVersionsOutput](t)(client.ListPolicyVersions(ctx, &iam.ListPolicyVersionsInput{
			PolicyArn: arn, MaxItems: aws.Int32(1), Marker: marker,
		}))
		for _, v := range page.Versions {
			pages = append(pages, aws.ToString(v.VersionId))
		}

		marker = page.Marker
		if marker == nil {
			break
		}
	}

	if want := []string{"v10", "v9", "v8", "v7", "v2"}; !slices.Equal(pages, want) {
		t.Errorf("versions = %v, want %v", pages, want)
	}

	unknown := aws.String("v99")
	_, err = client.GetPolicyVersion(ctx, &iam.GetPolicyVersionInput{PolicyArn: arn, VersionId: unknown})
	refused.add(t, "get_missing_version", err)
	refused.add(t, "delete_missing_version", remove("v99"))
	_, err = client.SetDefaultPolicyVersion(ctx, &iam.SetDefaultPolicyVersionInput{PolicyArn: arn, VersionId: unknown})
	refused.add(t, "set_default_missing_version", err)
	_, err = client.GetPolicyVersion(ctx, &iam.GetPolicyVersionInput{PolicyArn: missing, VersionId: unknown})
	refused.add(t, "get_of_missing_policy", err)
	_, err = client.DeletePolicyVersion(ctx, &iam.DeletePolicyVersionInput{PolicyArn: missing, VersionId: unknown})
	refused.add(t, "delete_of_missing_policy", err)
	_, err = client.SetDefaultPolicyVersion(ctx, &iam.SetDefaultPolicyVersionInput{PolicyArn: missing, VersionId: unknown})
	refused.add(t, "set_default_of_missing_policy", err)
	_, err = client.CreatePolicyVersion(ctx, &iam.CreatePolicyVersionInput{PolicyArn: missing, PolicyDocument: document("v1")})
	refused.add(t, "create_for_missing_policy", err)
	_, err = client.ListPolicyVersions(ctx, &iam.ListPolicyVersionsInput{PolicyArn: missing})
	refused.add(t, "list_of_missing_policy", err)

	golden.New(t).Assert(t.Name()+"_refused", refused)
}

// TestIAM_Tags covers the tags of a user and a role, whose keys are not
// distinguished by case.
func TestIAM_Tags(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()
	user, role := aws.String("iam-tags-user"), aws.String("iam-tags-role")
	refused := iamRefusals{}
	tag := func(key, value string) types.Tag { return types.Tag{Key: &key, Value: &value} }
	first := []types.Tag{tag("owner", "team-a"), tag("Name", "first")}
	second := []types.Tag{tag("name", "second"), tag("Env", "dev")}
	// Keys match by any case, and a key that names no tag is ignored.
	dropped := []string{"OWNER", "ENV", "no-such-tag"}

	createIAMTestUser(t, client, *user)
	iamOK[*iam.CreateRoleOutput](t)(client.CreateRole(ctx, &iam.CreateRoleInput{RoleName: role, AssumeRolePolicyDocument: aws.String(iamTrustPolicy)}))
	t.Cleanup(func() {
		_, _ = client.DeleteRole(context.Background(), &iam.DeleteRoleInput{RoleName: role})
	})

	ordered := golden.WithIgnoreOrder(false)

	for _, tags := range [][]types.Tag{first, second} {
		iamOK[*iam.TagUserOutput](t)(client.TagUser(ctx, &iam.TagUserInput{UserName: user, Tags: tags}))
		iamOK[*iam.TagRoleOutput](t)(client.TagRole(ctx, &iam.TagRoleInput{RoleName: role, Tags: tags}))
	}

	userTags := iamOK[*iam.ListUserTagsOutput](t)(client.ListUserTags(ctx, &iam.ListUserTagsInput{UserName: user}))
	golden.New(t, iamIgnore, ordered).Assert(t.Name()+"_user", userTags)
	roleTags := iamOK[*iam.ListRoleTagsOutput](t)(client.ListRoleTags(ctx, &iam.ListRoleTagsInput{RoleName: role}))
	golden.New(t, iamIgnore, ordered).Assert(t.Name()+"_role", roleTags)

	iamOK[*iam.UntagUserOutput](t)(client.UntagUser(ctx, &iam.UntagUserInput{UserName: user, TagKeys: dropped}))
	iamOK[*iam.UntagRoleOutput](t)(client.UntagRole(ctx, &iam.UntagRoleInput{RoleName: role, TagKeys: dropped}))

	got := iamOK[*iam.GetUserOutput](t)(client.GetUser(ctx, &iam.GetUserInput{UserName: user}))
	golden.New(t, iamIgnore).Assert(t.Name()+"_user_untagged", got.User.Tags)
	gotRole := iamOK[*iam.GetRoleOutput](t)(client.GetRole(ctx, &iam.GetRoleInput{RoleName: role}))
	golden.New(t, iamIgnore).Assert(t.Name()+"_role_untagged", gotRole.Role.Tags)

	many := make([]types.Tag, 0, 49)
	for i := range 49 {
		many = append(many, tag(strings.Repeat("k", i+1), "v"))
	}

	tagUser := func(name string, tags ...types.Tag) {
		_, err := client.TagUser(ctx, &iam.TagUserInput{UserName: user, Tags: tags})
		refused.add(t, name, err)
	}

	// One tag is left, so 49 more reach the quota of 50.
	iamOK[*iam.TagUserOutput](t)(client.TagUser(ctx, &iam.TagUserInput{UserName: user, Tags: many}))
	tagUser("fifty_first_tag", tag("extra", "v"))

	// A refused request changes nothing, not even a tag it would have replaced.
	tagUser("replacement_over_quota", tag("name", "changed"), tag("extra", "v"))

	kept := iamOK[*iam.ListUserTagsOutput](t)(client.ListUserTags(ctx, &iam.ListUserTagsInput{UserName: user}))
	if !slices.ContainsFunc(kept.Tags, func(k types.Tag) bool {
		return aws.ToString(k.Key) == "name" && aws.ToString(k.Value) == "second"
	}) {
		t.Errorf("a refused request changed the tags: %+v", kept.Tags)
	}

	tagUser("duplicate_keys", tag("Dup", "1"), tag("dup", "2"))
	tagUser("too_many_in_a_request", append(many, tag("a", "1"), tag("b", "2"))...)
	tagUser("no_tags", []types.Tag{}...)
	tagUser("forbidden_key", tag("bad#key", "v"))
	tagUser("forbidden_value", tag("k", "bad#value"))
	tagUser("long_key", tag(strings.Repeat("k", 129), "v"))
	tagUser("long_value", tag("k", strings.Repeat("v", 257)))

	_, err := client.UntagUser(ctx, &iam.UntagUserInput{UserName: user, TagKeys: []string{}})
	refused.add(t, "untag_no_keys", err)

	missing := aws.String(iamMissing)
	_, err = client.TagUser(ctx, &iam.TagUserInput{UserName: missing, Tags: first})
	refused.add(t, "tag_missing_user", err)
	_, err = client.UntagUser(ctx, &iam.UntagUserInput{UserName: missing, TagKeys: dropped})
	refused.add(t, "untag_missing_user", err)
	_, err = client.ListUserTags(ctx, &iam.ListUserTagsInput{UserName: missing})
	refused.add(t, "list_of_missing_user", err)
	_, err = client.TagRole(ctx, &iam.TagRoleInput{RoleName: missing, Tags: first})
	refused.add(t, "tag_missing_role", err)
	_, err = client.UntagRole(ctx, &iam.UntagRoleInput{RoleName: missing, TagKeys: dropped})
	refused.add(t, "untag_missing_role", err)
	_, err = client.ListRoleTags(ctx, &iam.ListRoleTagsInput{RoleName: missing})
	refused.add(t, "list_of_missing_role", err)

	golden.New(t).Assert(t.Name()+"_refused", refused)
}
