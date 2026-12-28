//go:build integration

package integration

import (
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
	"github.com/sivchari/golden"
)

const (
	smValidPolicy       = `{"Version":"2012-10-17","Statement":[{"Sid":"AllowAccount","Effect":"Allow","Principal":{"AWS":"arn:aws:iam::123456789012:root"},"Action":"secretsmanager:GetSecretValue","Resource":"*"}]}`
	smPublicPolicy      = `{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Principal":"*","Action":"secretsmanager:GetSecretValue","Resource":"*"}]}`
	smConditionalPolicy = `{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Principal":"*","Action":"secretsmanager:GetSecretValue","Resource":"*","Condition":{"StringEquals":{"aws:SourceVpc":"vpc-12345678"}}}]}`
)

// smPolicy returns the policy attached to the secret, empty when there is none.
func smPolicy(t *testing.T, client *secretsmanager.Client, name string) string {
	t.Helper()

	out, err := client.GetResourcePolicy(t.Context(), &secretsmanager.GetResourcePolicyInput{SecretId: aws.String(name)})
	if err != nil {
		t.Fatal(err)
	}

	return aws.ToString(out.ResourcePolicy)
}

func TestSecretsManager_ResourcePolicy(t *testing.T) {
	client := newSecretsManagerClient(t)
	ctx := t.Context()
	name := "sm-resource-policy"

	smCreateSecret(t, client, name, "value")

	attach := func(policy string) {
		t.Helper()

		// Naming an account, or restricting everyone with a Condition, is
		// not public access.
		if _, err := client.PutResourcePolicy(ctx, &secretsmanager.PutResourcePolicyInput{
			SecretId: aws.String(name), ResourcePolicy: aws.String(policy), BlockPublicPolicy: aws.Bool(true),
		}); err != nil {
			t.Fatalf("PutResourcePolicy(%s): %v", policy, err)
		}

		if got := smPolicy(t, client, name); got != policy {
			t.Errorf("policy = %s, want %s", got, policy)
		}
	}

	attach(smValidPolicy)
	attach(smConditionalPolicy)

	if _, err := client.DeleteResourcePolicy(ctx, &secretsmanager.DeleteResourcePolicyInput{SecretId: aws.String(name)}); err != nil {
		t.Fatal(err)
	}

	if got := smPolicy(t, client, name); got != "" {
		t.Errorf("policy after DeleteResourcePolicy = %s", got)
	}

	// Public access is allowed unless the caller asks to block it.
	if _, err := client.PutResourcePolicy(ctx, &secretsmanager.PutResourcePolicyInput{
		SecretId: aws.String(name), ResourcePolicy: aws.String(smPublicPolicy),
	}); err != nil {
		t.Fatal(err)
	}

	// A new secret of the name does not have the policy of the deleted one.
	if _, err := client.DeleteSecret(ctx, &secretsmanager.DeleteSecretInput{
		SecretId: aws.String(name), ForceDeleteWithoutRecovery: aws.Bool(true),
	}); err != nil {
		t.Fatal(err)
	}

	smCreateSecret(t, client, name, "value")

	if got := smPolicy(t, client, name); got != "" {
		t.Errorf("a new secret has the policy of the deleted one: %s", got)
	}
}

// TestCheckPolicySyntax covers the documents that are refused.
func TestSecretsManager_ValidateResourcePolicy(t *testing.T) {
	client := newSecretsManagerClient(t)
	ctx := t.Context()
	name := "sm-validate-policy"

	smCreateSecret(t, client, name, "value")

	// Without a secret, only the document is checked.
	for label, secretID := range map[string]*string{"document_only": nil, "with_secret": aws.String(name)} {
		out, err := client.ValidateResourcePolicy(ctx, &secretsmanager.ValidateResourcePolicyInput{
			SecretId: secretID, ResourcePolicy: aws.String(smValidPolicy),
		})
		if err != nil {
			t.Fatal(err)
		}

		golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_"+label, out)
	}

	if got := smPolicy(t, client, name); got != "" {
		t.Errorf("ValidateResourcePolicy attached a policy: %s", got)
	}

	for label, in := range map[string]*secretsmanager.ValidateResourcePolicyInput{
		"missing_secret": {SecretId: aws.String("sm-no-such-secret"), ResourcePolicy: aws.String(smValidPolicy)},
		"refused_policy": {ResourcePolicy: aws.String(`{"Statement":`)},
	} {
		_, err := client.ValidateResourcePolicy(ctx, in)
		golden.New(t).Assert(t.Name()+"_"+label, smErrorOf(t, err))
	}
}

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
		{name: "empty_policy", secretID: name, policy: ``},
		{name: "too_long", secretID: name, policy: smPaddedPolicy(20481)},
		{name: "public_policy_blocked", secretID: name, policy: smPublicPolicy, block: true},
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
	if got := smPolicy(t, client, name); strings.TrimSpace(got) != "" {
		t.Errorf("a rejected policy was attached: %s", got)
	}

	for label, call := range map[string]func(*string) error{
		"get": func(id *string) error {
			_, err := client.GetResourcePolicy(ctx, &secretsmanager.GetResourcePolicyInput{SecretId: id})

			return err
		},
		"delete": func(id *string) error {
			_, err := client.DeleteResourcePolicy(ctx, &secretsmanager.DeleteResourcePolicyInput{SecretId: id})

			return err
		},
	} {
		golden.New(t).Assert(t.Name()+"_"+label+"_missing_secret", smErrorOf(t, call(aws.String("sm-no-such-secret"))))
	}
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
