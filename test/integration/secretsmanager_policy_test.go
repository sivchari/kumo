//go:build integration

package integration

import (
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
	"github.com/sivchari/golden"
)

const smValidPolicy = `{"Version":"2012-10-17","Statement":[{"Sid":"AllowAccount","Effect":"Allow","Principal":{"AWS":"arn:aws:iam::123456789012:root"},"Action":"secretsmanager:GetSecretValue","Resource":"*"}]}`

func TestSecretsManager_ValidateResourcePolicy(t *testing.T) {
	client := newSecretsManagerClient(t)
	ctx := t.Context()
	name := "sm-validate-policy"

	smCreateSecret(t, client, name, "value")

	// Without a secret, only the document is checked.
	out, err := client.ValidateResourcePolicy(ctx, &secretsmanager.ValidateResourcePolicyInput{
		ResourcePolicy: aws.String(smValidPolicy),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_document_only", out)

	// With a secret, it must exist.
	out, err = client.ValidateResourcePolicy(ctx, &secretsmanager.ValidateResourcePolicyInput{
		SecretId:       aws.String(name),
		ResourcePolicy: aws.String(smValidPolicy),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_with_secret", out)

	// Validating does not attach the policy.
	got, err := client.GetResourcePolicy(ctx, &secretsmanager.GetResourcePolicyInput{SecretId: aws.String(name)})
	if err != nil {
		t.Fatal(err)
	}

	if got.ResourcePolicy != nil {
		t.Errorf("ValidateResourcePolicy attached a policy: %s", aws.ToString(got.ResourcePolicy))
	}
}

func TestSecretsManager_ValidateResourcePolicy_Errors(t *testing.T) {
	client := newSecretsManagerClient(t)
	ctx := t.Context()

	tests := []struct {
		name     string
		secretID *string
		policy   string
	}{
		{"missing_secret", aws.String("sm-no-such-secret"), smValidPolicy},
		{"not_json", nil, `{"Statement":`},
		{"not_an_object", nil, `["Statement"]`},
		{"unknown_document_element", nil, `{"Statement":[],"Extra":true}`},
		{"unsupported_version", nil, `{"Version":"2020-01-01","Statement":[{"Effect":"Allow","Principal":"*","Action":"*","Resource":"*"}]}`},
		{"missing_statement", nil, `{"Version":"2012-10-17"}`},
		{"bad_effect", nil, `{"Statement":[{"Effect":"Maybe","Principal":"*","Action":"*","Resource":"*"}]}`},
		{"missing_principal", nil, `{"Statement":[{"Effect":"Allow","Action":"*","Resource":"*"}]}`},
		{"missing_action", nil, `{"Statement":[{"Effect":"Allow","Principal":"*","Resource":"*"}]}`},
		{"missing_resource", nil, `{"Statement":[{"Effect":"Allow","Principal":"*","Action":"*"}]}`},
		{"action_of_wrong_type", nil, `{"Statement":[{"Effect":"Allow","Principal":"*","Action":7,"Resource":"*"}]}`},
		{"empty_policy", nil, ``},
	}

	for _, tt := range tests {
		_, err := client.ValidateResourcePolicy(ctx, &secretsmanager.ValidateResourcePolicyInput{
			SecretId:       tt.secretID,
			ResourcePolicy: aws.String(tt.policy),
		})
		golden.New(t).Assert(t.Name()+"_"+tt.name, smErrorOf(t, err))
	}
}

const (
	smPublicPolicy      = `{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Principal":"*","Action":"secretsmanager:GetSecretValue","Resource":"*"}]}`
	smConditionalPolicy = `{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Principal":"*","Action":"secretsmanager:GetSecretValue","Resource":"*","Condition":{"StringEquals":{"aws:SourceVpc":"vpc-12345678"}}}]}`
	// smPublicWithDenyPolicy denies one account and leaves the rest of the public in.
	smPublicWithDenyPolicy = `{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Principal":"*","Action":"secretsmanager:GetSecretValue","Resource":"*"},{"Effect":"Deny","Principal":{"AWS":"arn:aws:iam::123456789012:root"},"Action":"secretsmanager:*","Resource":"*"}]}`
)

func TestSecretsManager_PutResourcePolicy_Errors(t *testing.T) {
	client := newSecretsManagerClient(t)
	ctx := t.Context()
	name := "sm-put-policy-errors"

	smCreateSecret(t, client, name, "value")

	tests := []struct {
		name     string
		secretID string
		policy   string
		block    bool
	}{
		{name: "missing_secret", secretID: "sm-no-such-secret", policy: smValidPolicy},
		{name: "not_json", secretID: name, policy: `{"Statement":`},
		{name: "not_a_policy", secretID: name, policy: `{}`},
		{name: "missing_principal", secretID: name, policy: `{"Statement":[{"Effect":"Allow","Action":"*","Resource":"*"}]}`},
		{name: "other_service_action", secretID: name, policy: `{"Statement":[{"Effect":"Allow","Principal":"*","Action":"s3:GetObject","Resource":"*"}]}`},
		{name: "missing_resource", secretID: name, policy: `{"Statement":[{"Effect":"Allow","Principal":"*","Action":"secretsmanager:GetSecretValue"}]}`},
		{name: "empty_policy", secretID: name, policy: ``},
		{name: "too_long", secretID: name, policy: `{"Id":"` + strings.Repeat("x", 20480) + `"}`},
		{name: "public_policy_blocked", secretID: name, policy: smPublicPolicy, block: true},
		{name: "public_policy_with_deny_blocked", secretID: name, policy: smPublicWithDenyPolicy, block: true},
	}

	for _, tt := range tests {
		_, err := client.PutResourcePolicy(ctx, &secretsmanager.PutResourcePolicyInput{
			SecretId:          aws.String(tt.secretID),
			ResourcePolicy:    aws.String(tt.policy),
			BlockPublicPolicy: aws.Bool(tt.block),
		})
		golden.New(t).Assert(t.Name()+"_"+tt.name, smErrorOf(t, err))
	}

	// A rejected policy is not attached.
	got, err := client.GetResourcePolicy(ctx, &secretsmanager.GetResourcePolicyInput{SecretId: aws.String(name)})
	if err != nil {
		t.Fatal(err)
	}

	if got.ResourcePolicy != nil {
		t.Errorf("a rejected policy was attached: %s", aws.ToString(got.ResourcePolicy))
	}
}

func TestSecretsManager_PutResourcePolicy_BlockPublicPolicy(t *testing.T) {
	client := newSecretsManagerClient(t)
	ctx := t.Context()
	name := "sm-block-public-policy"

	smCreateSecret(t, client, name, "value")

	// Policies that name an account, or restrict a wildcard principal with a
	// Condition, pass the check.
	for _, policy := range []string{smValidPolicy, smConditionalPolicy} {
		if _, err := client.PutResourcePolicy(ctx, &secretsmanager.PutResourcePolicyInput{
			SecretId:          aws.String(name),
			ResourcePolicy:    aws.String(policy),
			BlockPublicPolicy: aws.Bool(true),
		}); err != nil {
			t.Fatalf("PutResourcePolicy(%s): %v", policy, err)
		}
	}

	got, err := client.GetResourcePolicy(ctx, &secretsmanager.GetResourcePolicyInput{SecretId: aws.String(name)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ARN", "ResultMetadata")).Assert(t.Name(), got)
}

func TestSecretsManager_ResourcePolicy_ScheduledForDeletion(t *testing.T) {
	client := newSecretsManagerClient(t)
	ctx := t.Context()
	name := "sm-policy-deleted-secret"

	smCreateSecret(t, client, name, "value")

	if _, err := client.DeleteSecret(ctx, &secretsmanager.DeleteSecretInput{
		SecretId:             aws.String(name),
		RecoveryWindowInDays: aws.Int64(7),
	}); err != nil {
		t.Fatal(err)
	}

	_, err := client.PutResourcePolicy(ctx, &secretsmanager.PutResourcePolicyInput{
		SecretId:       aws.String(name),
		ResourcePolicy: aws.String(smValidPolicy),
	})
	golden.New(t).Assert(t.Name()+"_put", smErrorOf(t, err))

	_, err = client.GetResourcePolicy(ctx, &secretsmanager.GetResourcePolicyInput{SecretId: aws.String(name)})
	golden.New(t).Assert(t.Name()+"_get", smErrorOf(t, err))

	_, err = client.DeleteResourcePolicy(ctx, &secretsmanager.DeleteResourcePolicyInput{SecretId: aws.String(name)})
	golden.New(t).Assert(t.Name()+"_delete", smErrorOf(t, err))
}
