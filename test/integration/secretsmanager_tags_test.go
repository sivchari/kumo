//go:build integration

package integration

import (
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager/types"
	"github.com/sivchari/golden"
)

// smTagsOf returns the tags DescribeSecret reports, sorted by key.
func smTagsOf(t *testing.T, client *secretsmanager.Client, name string) []types.Tag {
	t.Helper()

	out, err := client.DescribeSecret(t.Context(), &secretsmanager.DescribeSecretInput{SecretId: aws.String(name)})
	if err != nil {
		t.Fatal(err)
	}

	return out.Tags
}

func TestSecretsManager_Tags(t *testing.T) {
	client := newSecretsManagerClient(t)
	ctx := t.Context()
	name := "sm-tags"

	if _, err := client.CreateSecret(ctx, &secretsmanager.CreateSecretInput{
		Name:         aws.String(name),
		SecretString: aws.String("value"),
		Tags:         []types.Tag{{Key: aws.String("env"), Value: aws.String("dev")}},
	}); err != nil {
		t.Fatal(err)
	}

	smCleanup(t, client, name)

	golden.New(t).Assert(t.Name()+"_created", smTagsOf(t, client, name))

	// TagResource appends and overwrites the value of an existing key.
	tagOut, err := client.TagResource(ctx, &secretsmanager.TagResourceInput{
		SecretId: aws.String(name),
		Tags: []types.Tag{
			{Key: aws.String("env"), Value: aws.String("prod")},
			{Key: aws.String("team"), Value: aws.String("payments")},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_tag_response", tagOut)
	golden.New(t).Assert(t.Name()+"_tagged", smTagsOf(t, client, name))

	// ListSecrets reports the tags and can select on them.
	list, err := client.ListSecrets(ctx, &secretsmanager.ListSecretsInput{
		Filters: []types.Filter{{Key: types.FilterNameStringTypeTagKey, Values: []string{"team"}}},
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(list.SecretList) != 1 || aws.ToString(list.SecretList[0].Name) != name {
		t.Fatalf("tag-key filter returned %d secrets, want only %s", len(list.SecretList), name)
	}

	golden.New(t).Assert(t.Name()+"_listed", list.SecretList[0].Tags)

	// UntagResource removes by key and ignores keys the secret does not have.
	untagOut, err := client.UntagResource(ctx, &secretsmanager.UntagResourceInput{
		SecretId: aws.String(name),
		TagKeys:  []string{"env", "never-set"},
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_untag_response", untagOut)
	golden.New(t).Assert(t.Name()+"_untagged", smTagsOf(t, client, name))

	if _, err := client.UntagResource(ctx, &secretsmanager.UntagResourceInput{
		SecretId: aws.String(name), TagKeys: []string{"team"},
	}); err != nil {
		t.Fatal(err)
	}

	if tags := smTagsOf(t, client, name); len(tags) != 0 {
		t.Errorf("tags after removing them all = %v, want none", tags)
	}
}

func TestSecretsManager_Tags_Errors(t *testing.T) {
	client := newSecretsManagerClient(t)
	ctx := t.Context()
	name := "sm-tags-errors"

	smCreateSecret(t, client, name, "value")

	tag := func(k, v string) types.Tag { return types.Tag{Key: aws.String(k), Value: aws.String(v)} }

	tests := []struct {
		name string
		run  func() error
	}{
		{"tag_missing_secret", func() error {
			_, err := client.TagResource(ctx, &secretsmanager.TagResourceInput{SecretId: aws.String("sm-no-such-secret"), Tags: []types.Tag{tag("a", "b")}})

			return err
		}},
		{"untag_missing_secret", func() error {
			_, err := client.UntagResource(ctx, &secretsmanager.UntagResourceInput{SecretId: aws.String("sm-no-such-secret"), TagKeys: []string{"a"}})

			return err
		}},
		{"reserved_prefix", func() error {
			_, err := client.TagResource(ctx, &secretsmanager.TagResourceInput{SecretId: aws.String(name), Tags: []types.Tag{tag("aws:owner", "x")}})

			return err
		}},
		{"duplicate_keys", func() error {
			_, err := client.TagResource(ctx, &secretsmanager.TagResourceInput{SecretId: aws.String(name), Tags: []types.Tag{tag("a", "1"), tag("a", "2")}})

			return err
		}},
		{"key_too_long", func() error {
			_, err := client.TagResource(ctx, &secretsmanager.TagResourceInput{SecretId: aws.String(name), Tags: []types.Tag{tag(strings.Repeat("k", 129), "x")}})

			return err
		}},
		{"value_too_long", func() error {
			_, err := client.TagResource(ctx, &secretsmanager.TagResourceInput{SecretId: aws.String(name), Tags: []types.Tag{tag("k", strings.Repeat("v", 257))}})

			return err
		}},
		{"no_tags", func() error {
			_, err := client.TagResource(ctx, &secretsmanager.TagResourceInput{SecretId: aws.String(name), Tags: []types.Tag{}})

			return err
		}},
		{"no_tag_keys", func() error {
			_, err := client.UntagResource(ctx, &secretsmanager.UntagResourceInput{SecretId: aws.String(name), TagKeys: []string{}})

			return err
		}},
	}

	for _, tt := range tests {
		golden.New(t).Assert(t.Name()+"_"+tt.name, smErrorOf(t, tt.run()))
	}

	// More than 50 tags is over the limit, however they are added.
	many := make([]types.Tag, 0, 51)
	for i := range 51 {
		many = append(many, tag("key-"+strings.Repeat("x", i), "v"))
	}

	_, err := client.TagResource(ctx, &secretsmanager.TagResourceInput{SecretId: aws.String(name), Tags: many})
	golden.New(t).Assert(t.Name()+"_too_many_tags", smErrorOf(t, err))
}

func TestSecretsManager_CreateSecret_InvalidTags(t *testing.T) {
	client := newSecretsManagerClient(t)

	_, err := client.CreateSecret(t.Context(), &secretsmanager.CreateSecretInput{
		Name:         aws.String("sm-create-invalid-tags"),
		SecretString: aws.String("value"),
		Tags:         []types.Tag{{Key: aws.String("aws:reserved"), Value: aws.String("x")}},
	})
	golden.New(t).Assert(t.Name(), smErrorOf(t, err))
}

func TestSecretsManager_RestoreSecret(t *testing.T) {
	client := newSecretsManagerClient(t)
	ctx := t.Context()
	name := "sm-restore"

	versionID := smCreateSecret(t, client, name, "value")

	deleted, err := client.DeleteSecret(ctx, &secretsmanager.DeleteSecretInput{
		SecretId:             aws.String(name),
		RecoveryWindowInDays: aws.Int64(7),
	})
	if err != nil {
		t.Fatal(err)
	}

	if deleted.DeletionDate == nil {
		t.Fatal("DeleteSecret returned no DeletionDate")
	}

	// A secret in its recovery window is described but cannot be read, tagged or rotated.
	described, err := client.DescribeSecret(ctx, &secretsmanager.DescribeSecretInput{SecretId: aws.String(name)})
	if err != nil {
		t.Fatal(err)
	}

	if described.DeletedDate == nil {
		t.Error("DescribeSecret reports no DeletedDate for a secret scheduled for deletion")
	}

	_, err = client.GetSecretValue(ctx, &secretsmanager.GetSecretValueInput{SecretId: aws.String(name)})
	golden.New(t).Assert(t.Name()+"_get_while_deleted", smErrorOf(t, err))

	_, err = client.UpdateSecretVersionStage(ctx, &secretsmanager.UpdateSecretVersionStageInput{
		SecretId: aws.String(name), VersionStage: aws.String("blue"), MoveToVersionId: aws.String(versionID),
	})
	golden.New(t).Assert(t.Name()+"_move_stage_while_deleted", smErrorOf(t, err))

	_, err = client.PutSecretValue(ctx, &secretsmanager.PutSecretValueInput{SecretId: aws.String(name), SecretString: aws.String("x")})
	golden.New(t).Assert(t.Name()+"_put_while_deleted", smErrorOf(t, err))

	_, err = client.TagResource(ctx, &secretsmanager.TagResourceInput{
		SecretId: aws.String(name), Tags: []types.Tag{{Key: aws.String("a"), Value: aws.String("b")}},
	})
	golden.New(t).Assert(t.Name()+"_tag_while_deleted", smErrorOf(t, err))

	_, err = client.CreateSecret(ctx, &secretsmanager.CreateSecretInput{Name: aws.String(name), SecretString: aws.String("again")})
	golden.New(t).Assert(t.Name()+"_create_while_deleted", smErrorOf(t, err))

	// A repeated delete keeps the original deletion date.
	again, err := client.DeleteSecret(ctx, &secretsmanager.DeleteSecretInput{SecretId: aws.String(name), RecoveryWindowInDays: aws.Int64(30)})
	if err != nil {
		t.Fatal(err)
	}

	if !again.DeletionDate.Equal(*deleted.DeletionDate) {
		t.Errorf("repeated DeleteSecret moved DeletionDate from %v to %v", deleted.DeletionDate, again.DeletionDate)
	}

	restored, err := client.RestoreSecret(ctx, &secretsmanager.RestoreSecretInput{SecretId: aws.String(name)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ARN", "ResultMetadata")).Assert(t.Name()+"_restored", restored)

	described, err = client.DescribeSecret(ctx, &secretsmanager.DescribeSecretInput{SecretId: aws.String(name)})
	if err != nil {
		t.Fatal(err)
	}

	if described.DeletedDate != nil {
		t.Errorf("DeletedDate = %v after RestoreSecret, want none", described.DeletedDate)
	}

	got, err := client.GetSecretValue(ctx, &secretsmanager.GetSecretValueInput{SecretId: aws.String(name)})
	if err != nil {
		t.Fatalf("GetSecretValue after restore: %v", err)
	}

	if aws.ToString(got.SecretString) != "value" {
		t.Errorf("value after restore = %q, want value", aws.ToString(got.SecretString))
	}

	// Restoring a secret that is not scheduled for deletion changes nothing.
	if _, err := client.RestoreSecret(ctx, &secretsmanager.RestoreSecretInput{SecretId: aws.String(name)}); err != nil {
		t.Errorf("RestoreSecret on a live secret: %v", err)
	}

	_, err = client.RestoreSecret(ctx, &secretsmanager.RestoreSecretInput{SecretId: aws.String("sm-no-such-secret")})
	golden.New(t).Assert(t.Name()+"_missing_secret", smErrorOf(t, err))
}

func TestSecretsManager_DeleteSecret_Validation(t *testing.T) {
	client := newSecretsManagerClient(t)
	ctx := t.Context()
	name := "sm-delete-validation"

	smCreateSecret(t, client, name, "value")

	_, err := client.DeleteSecret(ctx, &secretsmanager.DeleteSecretInput{
		SecretId:                   aws.String(name),
		RecoveryWindowInDays:       aws.Int64(7),
		ForceDeleteWithoutRecovery: aws.Bool(true),
	})
	golden.New(t).Assert(t.Name()+"_window_and_force", smErrorOf(t, err))

	for _, window := range []struct {
		label string
		days  int64
	}{{"below_minimum", 6}, {"above_maximum", 31}} {
		_, err = client.DeleteSecret(ctx, &secretsmanager.DeleteSecretInput{SecretId: aws.String(name), RecoveryWindowInDays: aws.Int64(window.days)})
		golden.New(t).Assert(t.Name()+"_window_"+window.label, smErrorOf(t, err))
	}

	_, err = client.DeleteSecret(ctx, &secretsmanager.DeleteSecretInput{SecretId: aws.String("sm-never-created")})
	golden.New(t).Assert(t.Name()+"_missing_secret", smErrorOf(t, err))

	// Forcing the deletion of a secret that does not exist is not an error.
	forced, err := client.DeleteSecret(ctx, &secretsmanager.DeleteSecretInput{
		SecretId:                   aws.String("sm-never-created"),
		ForceDeleteWithoutRecovery: aws.Bool(true),
	})
	if err != nil {
		t.Fatalf("force delete of a missing secret: %v", err)
	}

	golden.New(t, golden.WithIgnoreFields("ARN", "DeletionDate", "ResultMetadata")).Assert(t.Name()+"_force_missing", forced)

	// Force-deleting a secret in its recovery window removes it immediately.
	if _, err := client.DeleteSecret(ctx, &secretsmanager.DeleteSecretInput{SecretId: aws.String(name), RecoveryWindowInDays: aws.Int64(7)}); err != nil {
		t.Fatal(err)
	}

	if _, err := client.DeleteSecret(ctx, &secretsmanager.DeleteSecretInput{
		SecretId: aws.String(name), ForceDeleteWithoutRecovery: aws.Bool(true),
	}); err != nil {
		t.Fatal(err)
	}

	_, err = client.DescribeSecret(ctx, &secretsmanager.DescribeSecretInput{SecretId: aws.String(name)})
	golden.New(t).Assert(t.Name()+"_describe_after_force", smErrorOf(t, err))
}
