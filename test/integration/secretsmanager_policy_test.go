//go:build integration

package integration

import (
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
