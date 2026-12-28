//go:build integration

package integration

import (
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager/types"
	"github.com/sivchari/golden"
)

// smAssertDaysAhead checks that date is days from now.
func smAssertDaysAhead(t *testing.T, date *time.Time, days int) {
	t.Helper()

	if date == nil {
		t.Fatalf("no date, want one %d days ahead", days)
	}

	if ahead := time.Until(*date) - time.Duration(days)*24*time.Hour; ahead.Abs() > time.Hour {
		t.Errorf("date = %v, want %d days ahead", date, days)
	}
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

	smAssertDaysAhead(t, deleted.DeletionDate, 7)

	// A secret in its recovery window is described but cannot be read or changed.
	described, err := client.DescribeSecret(ctx, &secretsmanager.DescribeSecretInput{SecretId: aws.String(name)})
	if err != nil {
		t.Fatal(err)
	}

	if described.DeletedDate == nil {
		t.Error("DescribeSecret reports no DeletedDate for a secret scheduled for deletion")
	}

	// ListSecrets leaves it out unless asked for it.
	for _, planned := range []bool{false, true} {
		listed, err := client.ListSecrets(ctx, &secretsmanager.ListSecretsInput{
			Filters:                []types.Filter{{Key: types.FilterNameStringTypeName, Values: []string{name}}},
			IncludePlannedDeletion: aws.Bool(planned),
		})
		if err != nil {
			t.Fatal(err)
		}

		if !planned && len(listed.SecretList) != 0 {
			t.Errorf("ListSecrets reports a secret scheduled for deletion")
		}

		if planned && (len(listed.SecretList) != 1 || listed.SecretList[0].DeletedDate == nil) {
			t.Errorf("ListSecrets with IncludePlannedDeletion = %+v, want the secret with its DeletedDate", listed.SecretList)
		}
	}

	_, err = client.GetSecretValue(ctx, &secretsmanager.GetSecretValueInput{SecretId: aws.String(name)})
	golden.New(t).Assert(t.Name()+"_get_while_deleted", smErrorOf(t, err))

	_, err = client.UpdateSecretVersionStage(ctx, &secretsmanager.UpdateSecretVersionStageInput{
		SecretId: aws.String(name), VersionStage: aws.String("blue"), MoveToVersionId: aws.String(versionID),
	})
	golden.New(t).Assert(t.Name()+"_move_stage_while_deleted", smErrorOf(t, err))

	_, err = client.PutSecretValue(ctx, &secretsmanager.PutSecretValueInput{SecretId: aws.String(name), SecretString: aws.String("x")})
	golden.New(t).Assert(t.Name()+"_put_while_deleted", smErrorOf(t, err))

	_, err = client.UpdateSecret(ctx, &secretsmanager.UpdateSecretInput{SecretId: aws.String(name), Description: aws.String("x")})
	golden.New(t).Assert(t.Name()+"_update_while_deleted", smErrorOf(t, err))

	_, err = client.TagResource(ctx, &secretsmanager.TagResourceInput{
		SecretId: aws.String(name), Tags: []types.Tag{{Key: aws.String("a"), Value: aws.String("b")}},
	})
	golden.New(t).Assert(t.Name()+"_tag_while_deleted", smErrorOf(t, err))

	_, err = client.UntagResource(ctx, &secretsmanager.UntagResourceInput{SecretId: aws.String(name), TagKeys: []string{"a"}})
	golden.New(t).Assert(t.Name()+"_untag_while_deleted", smErrorOf(t, err))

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

	got := smValue(t, client, &secretsmanager.GetSecretValueInput{SecretId: aws.String(name)})
	if aws.ToString(got.SecretString) != "value" {
		t.Errorf("value after restore = %q, want value", aws.ToString(got.SecretString))
	}

	// Without a window the secret is kept for 30 days.
	defaulted, err := client.DeleteSecret(ctx, &secretsmanager.DeleteSecretInput{SecretId: aws.String(name)})
	if err != nil {
		t.Fatal(err)
	}

	smAssertDaysAhead(t, defaulted.DeletionDate, 30)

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
	if _, err := client.DeleteSecret(ctx, &secretsmanager.DeleteSecretInput{SecretId: aws.String(name), RecoveryWindowInDays: aws.Int64(30)}); err != nil {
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
