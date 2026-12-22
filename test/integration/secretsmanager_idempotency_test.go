//go:build integration

package integration

import (
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
	"github.com/sivchari/golden"
)

func TestSecretsManager_CreateSecret_ClientRequestToken(t *testing.T) {
	client := newSecretsManagerClient(t)
	ctx := t.Context()
	name := "sm-create-idempotency"

	const (
		token      = "aaaaaaaa-1111-2222-3333-444444444444"
		otherToken = "bbbbbbbb-1111-2222-3333-444444444444"
	)

	create := func(clientToken, value string) (*secretsmanager.CreateSecretOutput, error) {
		return client.CreateSecret(ctx, &secretsmanager.CreateSecretInput{
			Name:               aws.String(name),
			ClientRequestToken: aws.String(clientToken),
			SecretString:       aws.String(value),
		})
	}

	first, err := create(token, "value")
	if err != nil {
		t.Fatal(err)
	}

	smCleanup(t, client, name)

	// The same token and value is a retry: the request is ignored.
	retry, err := create(token, "value")
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ARN", "ResultMetadata")).Assert(t.Name()+"_retry", retry)

	if aws.ToString(retry.ARN) != aws.ToString(first.ARN) {
		t.Errorf("retry ARN = %s, want %s", aws.ToString(retry.ARN), aws.ToString(first.ARN))
	}

	_, err = create(token, "another value")
	golden.New(t).Assert(t.Name()+"_same_token_different_value", smErrorOf(t, err))

	_, err = create(otherToken, "value")
	golden.New(t).Assert(t.Name()+"_different_token", smErrorOf(t, err))

	// A retry that arrives after the value moved on still names its own version.
	smPutValue(t, client, name, "newer")

	late, err := create(token, "value")
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ARN", "ResultMetadata")).Assert(t.Name()+"_late_retry", late)
}

func TestSecretsManager_UpdateSecret_UsedClientRequestToken(t *testing.T) {
	client := newSecretsManagerClient(t)
	ctx := t.Context()
	name := "sm-update-used-token"

	v1 := smCreateSecret(t, client, name, "value")

	// Even with the same value, a token naming a version is refused, and
	// nothing else of the request is applied.
	_, err := client.UpdateSecret(ctx, &secretsmanager.UpdateSecretInput{
		SecretId:           aws.String(name),
		ClientRequestToken: aws.String(v1),
		SecretString:       aws.String("value"),
		Description:        aws.String("must not be applied"),
	})
	golden.New(t).Assert(t.Name()+"_error", smErrorOf(t, err))

	described, err := client.DescribeSecret(ctx, &secretsmanager.DescribeSecretInput{SecretId: aws.String(name)})
	if err != nil {
		t.Fatal(err)
	}

	if described.Description != nil {
		t.Errorf("Description = %q after a refused update, want none", aws.ToString(described.Description))
	}
}
