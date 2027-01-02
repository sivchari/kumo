//go:build integration

package integration

import (
	"context"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager/types"
	"github.com/sivchari/golden"
)

// smReplicaCleanup removes the replicas of the secret when the test ends. Call
// it after smCleanup, because a secret with replicas can't be deleted.
func smReplicaCleanup(t *testing.T, client *secretsmanager.Client, name string, regions ...string) {
	t.Helper()

	t.Cleanup(func() {
		_, _ = client.RemoveRegionsFromReplication(context.Background(), &secretsmanager.RemoveRegionsFromReplicationInput{
			SecretId:             aws.String(name),
			RemoveReplicaRegions: regions,
		})
	})
}

func TestSecretsManager_Replication(t *testing.T) {
	client := newSecretsManagerClient(t)
	ctx := t.Context()
	name := "sm-replication"

	created, err := client.CreateSecret(ctx, &secretsmanager.CreateSecretInput{
		Name:              aws.String(name),
		SecretString:      aws.String("value"),
		AddReplicaRegions: []types.ReplicaRegionType{{Region: aws.String("eu-west-1")}},
	})
	if err != nil {
		t.Fatal(err)
	}

	smCleanup(t, client, name)
	smReplicaCleanup(t, client, name, "eu-west-1", "ap-northeast-1")

	golden.New(t, golden.WithIgnoreFields("ARN", "VersionId", "ResultMetadata")).Assert(t.Name()+"_created", created)

	replicated, err := client.ReplicateSecretToRegions(ctx, &secretsmanager.ReplicateSecretToRegionsInput{
		SecretId: aws.String(name),
		AddReplicaRegions: []types.ReplicaRegionType{
			{Region: aws.String("ap-northeast-1"), KmsKeyId: aws.String("alias/replica")},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ARN", "ResultMetadata")).Assert(t.Name()+"_replicated", replicated)

	// A Region that already has a replica takes the new key and is not repeated.
	again, err := client.ReplicateSecretToRegions(ctx, &secretsmanager.ReplicateSecretToRegionsInput{
		SecretId:          aws.String(name),
		AddReplicaRegions: []types.ReplicaRegionType{{Region: aws.String("ap-northeast-1"), KmsKeyId: aws.String("alias/rotated")}},
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ARN", "ResultMetadata")).Assert(t.Name()+"_replicated_again", again)

	described, err := client.DescribeSecret(ctx, &secretsmanager.DescribeSecretInput{SecretId: aws.String(name)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ARN", "CreatedDate", "LastChangedDate", "VersionIdsToStages", "ResultMetadata")).
		Assert(t.Name()+"_described", described)

	// A secret with replicas can't be deleted, not even by force.
	_, err = client.DeleteSecret(ctx, &secretsmanager.DeleteSecretInput{
		SecretId: aws.String(name), ForceDeleteWithoutRecovery: aws.Bool(true),
	})
	golden.New(t).Assert(t.Name()+"_delete_with_replicas", smErrorOf(t, err))

	removed, err := client.RemoveRegionsFromReplication(ctx, &secretsmanager.RemoveRegionsFromReplicationInput{
		SecretId: aws.String(name), RemoveReplicaRegions: []string{"eu-west-1"},
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ARN", "ResultMetadata")).Assert(t.Name()+"_removed", removed)

	if _, err := client.RemoveRegionsFromReplication(ctx, &secretsmanager.RemoveRegionsFromReplicationInput{
		SecretId: aws.String(name), RemoveReplicaRegions: []string{"ap-northeast-1"},
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := client.DeleteSecret(ctx, &secretsmanager.DeleteSecretInput{
		SecretId: aws.String(name), ForceDeleteWithoutRecovery: aws.Bool(true),
	}); err != nil {
		t.Errorf("DeleteSecret after removing every replica: %v", err)
	}
}

func TestSecretsManager_ListSecrets_PrimaryRegion(t *testing.T) {
	client := newSecretsManagerClient(t)
	ctx := t.Context()
	name := "sm-primary-region"

	// A GovCloud Region name has more parts than most.
	if _, err := client.CreateSecret(ctx, &secretsmanager.CreateSecretInput{
		Name:              aws.String(name),
		SecretString:      aws.String("value"),
		AddReplicaRegions: []types.ReplicaRegionType{{Region: aws.String("eu-west-1")}, {Region: aws.String("us-gov-west-1")}},
	}); err != nil {
		t.Fatal(err)
	}

	smCleanup(t, client, name)
	smReplicaCleanup(t, client, name, "eu-west-1", "us-gov-west-1")

	// The filter reads the primary Region, not those of the replicas.
	tests := []struct {
		name  string
		value string
	}{
		{"primary", "us-east-1"},
		{"replica_region", "eu-west-1"},
	}

	for _, tt := range tests {
		listed, err := client.ListSecrets(ctx, &secretsmanager.ListSecretsInput{
			// The name filter leaves out the secrets of other tests.
			Filters: []types.Filter{
				{Key: types.FilterNameStringTypeName, Values: []string{name}},
				{Key: types.FilterNameStringTypePrimaryRegion, Values: []string{tt.value}},
			},
		})
		if err != nil {
			t.Fatal(err)
		}

		golden.New(t, golden.WithIgnoreFields(
			"ARN", "CreatedDate", "LastChangedDate", "SecretVersionsToStages", "ResultMetadata",
		)).Assert(t.Name()+"_"+tt.name, listed)
	}
}

func TestSecretsManager_Replication_Errors(t *testing.T) {
	client := newSecretsManagerClient(t)
	ctx := t.Context()
	name := "sm-replication-errors"

	smCreateSecret(t, client, name, "value")

	replicate := func(id string, regions ...string) error {
		replicas := make([]types.ReplicaRegionType, 0, len(regions))
		for _, region := range regions {
			replicas = append(replicas, types.ReplicaRegionType{Region: aws.String(region)})
		}

		_, err := client.ReplicateSecretToRegions(ctx, &secretsmanager.ReplicateSecretToRegionsInput{
			SecretId: aws.String(id), AddReplicaRegions: replicas,
		})

		return err
	}

	remove := func(id string, regions ...string) error {
		_, err := client.RemoveRegionsFromReplication(ctx, &secretsmanager.RemoveRegionsFromReplicationInput{
			SecretId: aws.String(id), RemoveReplicaRegions: append([]string{}, regions...),
		})

		return err
	}

	_, createInOwnRegion := client.CreateSecret(ctx, &secretsmanager.CreateSecretInput{
		Name:              aws.String(uniqueName("sm-replica-own-region")),
		SecretString:      aws.String("value"),
		AddReplicaRegions: []types.ReplicaRegionType{{Region: aws.String("us-east-1")}},
	})

	tests := []struct {
		name string
		err  error
	}{
		{"create_primary_region", createInOwnRegion},
		{"replicate_missing_secret", replicate("sm-no-such-secret", "eu-west-1")},
		{"replicate_no_regions", replicate(name)},
		{"replicate_invalid_region", replicate(name, "Ireland")},
		{"replicate_primary_region", replicate(name, "us-east-1")},
		{"replicate_repeated_region", replicate(name, "eu-west-1", "eu-west-1")},
		{"remove_missing_secret", remove("sm-no-such-secret", "eu-west-1")},
		{"remove_no_regions", remove(name)},
		{"remove_invalid_region", remove(name, "Ireland")},
	}

	for _, tt := range tests {
		golden.New(t).Assert(t.Name()+"_"+tt.name, smErrorOf(t, tt.err))
	}

	if _, err := client.DeleteSecret(ctx, &secretsmanager.DeleteSecretInput{
		SecretId: aws.String(name), RecoveryWindowInDays: aws.Int64(7),
	}); err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name()+"_replicate_while_deleted", smErrorOf(t, replicate(name, "eu-west-1")))
	golden.New(t).Assert(t.Name()+"_remove_while_deleted", smErrorOf(t, remove(name, "eu-west-1")))
}

func TestSecretsManager_RemoveRegionsFromReplication_NotReplicated(t *testing.T) {
	client := newSecretsManagerClient(t)
	name := "sm-replication-none"

	smCreateSecret(t, client, name, "value")

	// A Region without a replica is ignored, and the list is empty, not null.
	removed, err := client.RemoveRegionsFromReplication(t.Context(), &secretsmanager.RemoveRegionsFromReplicationInput{
		SecretId: aws.String(name), RemoveReplicaRegions: []string{"eu-west-1"},
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ARN", "ResultMetadata")).Assert(t.Name(), removed)
}
