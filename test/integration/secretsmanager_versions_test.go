//go:build integration

package integration

import (
	"fmt"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
	"github.com/sivchari/golden"
)

// smVersionView is a version in a ListSecretVersionIds page, with its ID
// replaced by an alias.
type smVersionView struct {
	Alias  string
	Stages []string
}

// smListVersions pages through ListSecretVersionIds and returns each page as
// the aliased versions it holds.
func smListVersions(t *testing.T, client *secretsmanager.Client, name string, aliases map[string]string, includeDeprecated bool, pageSize int32) [][]smVersionView {
	t.Helper()

	var (
		pages [][]smVersionView
		token *string
	)

	for {
		out, err := client.ListSecretVersionIds(t.Context(), &secretsmanager.ListSecretVersionIdsInput{
			SecretId:          aws.String(name),
			IncludeDeprecated: aws.Bool(includeDeprecated),
			MaxResults:        aws.Int32(pageSize),
			NextToken:         token,
		})
		if err != nil {
			t.Fatal(err)
		}

		page := make([]smVersionView, 0, len(out.Versions))
		for _, v := range out.Versions {
			page = append(page, smVersionView{Alias: aliases[aws.ToString(v.VersionId)], Stages: v.VersionStages})
		}

		pages = append(pages, page)

		if out.NextToken == nil {
			return pages
		}

		token = out.NextToken
	}
}

// An empty Description or KmsKeyId clears it, and a new key takes over the
// versions labelled AWSCURRENT, AWSPENDING and AWSPREVIOUS.
func TestSecretsManager_UpdateSecret_KeyAndDescription(t *testing.T) {
	client := newSecretsManagerClient(t)
	ctx := t.Context()
	name := "sm-update-key"

	created, err := client.CreateSecret(ctx, &secretsmanager.CreateSecretInput{
		Name: aws.String(name), SecretString: aws.String("one"),
		Description: aws.String("d"), KmsKeyId: aws.String("alias/one"),
	})
	if err != nil {
		t.Fatal(err)
	}

	smCleanup(t, client, name)

	aliases := map[string]string{aws.ToString(created.VersionId): "kept_label"}
	// The first version gets a label of its own, which keeps its key.
	if _, err := client.UpdateSecretVersionStage(ctx, &secretsmanager.UpdateSecretVersionStageInput{
		SecretId: aws.String(name), VersionStage: aws.String("mine"), MoveToVersionId: created.VersionId,
	}); err != nil {
		t.Fatal(err)
	}

	aliases[smPutValue(t, client, name, "two")] = "previous"
	aliases[smPutValue(t, client, name, "three")] = "current"
	aliases[smPutValue(t, client, name, "four", "AWSPENDING")] = "pending"

	state := func() map[string]any {
		t.Helper()

		described, err := client.DescribeSecret(ctx, &secretsmanager.DescribeSecretInput{SecretId: aws.String(name)})
		if err != nil {
			t.Fatal(err)
		}

		listed, err := client.ListSecretVersionIds(ctx, &secretsmanager.ListSecretVersionIdsInput{SecretId: aws.String(name)})
		if err != nil {
			t.Fatal(err)
		}

		keys := map[string][]string{}
		for _, v := range listed.Versions {
			keys[aliases[aws.ToString(v.VersionId)]] = v.KmsKeyIds
		}

		return map[string]any{"description": described.Description, "key": described.KmsKeyId, "versions": keys}
	}
	update := func(in secretsmanager.UpdateSecretInput) map[string]any {
		t.Helper()

		in.SecretId = aws.String(name)
		if _, err := client.UpdateSecret(ctx, &in); err != nil {
			t.Fatal(err)
		}

		return state()
	}

	states := map[string]any{}
	states["rekeyed"] = update(secretsmanager.UpdateSecretInput{KmsKeyId: aws.String("alias/two")})
	states["nothing_said"] = update(secretsmanager.UpdateSecretInput{})
	states["cleared"] = update(secretsmanager.UpdateSecretInput{Description: aws.String(""), KmsKeyId: aws.String("")})

	golden.New(t).Assert(t.Name()+"_states", states)
}

func TestSecretsManager_ListSecretVersionIds(t *testing.T) {
	client := newSecretsManagerClient(t)
	name := "sm-list-version-ids"

	v1 := smCreateSecret(t, client, name, "one")
	v2 := smPutValue(t, client, name, "two")
	v3 := smPutValue(t, client, name, "three")
	aliases := map[string]string{v1: "v1", v2: "v2", v3: "v3"}

	// v1 lost its last label when v3 became current, so it is deprecated.
	golden.New(t).Assert(t.Name()+"_default", smListVersions(t, client, name, aliases, false, 100))
	golden.New(t).Assert(t.Name()+"_include_deprecated", smListVersions(t, client, name, aliases, true, 100))
	golden.New(t).Assert(t.Name()+"_paged", smListVersions(t, client, name, aliases, true, 2))

	out, err := client.ListSecretVersionIds(t.Context(), &secretsmanager.ListSecretVersionIdsInput{SecretId: aws.String(name)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ARN", "ResultMetadata", "Versions")).Assert(t.Name()+"_envelope", out)

	for _, v := range out.Versions {
		if v.CreatedDate == nil {
			t.Errorf("version %s has no CreatedDate", aws.ToString(v.VersionId))
		}
	}
}

func TestSecretsManager_ListSecretVersionIds_Errors(t *testing.T) {
	client := newSecretsManagerClient(t)
	name := "sm-list-version-ids-errors"

	smCreateSecret(t, client, name, "one")

	_, err := client.ListSecretVersionIds(t.Context(), &secretsmanager.ListSecretVersionIdsInput{SecretId: aws.String("sm-no-such-secret")})
	golden.New(t).Assert(t.Name()+"_missing_secret", smErrorOf(t, err))

	_, err = client.ListSecretVersionIds(t.Context(), &secretsmanager.ListSecretVersionIdsInput{
		SecretId:  aws.String(name),
		NextToken: aws.String("not-a-token"),
	})
	golden.New(t).Assert(t.Name()+"_invalid_next_token", smErrorOf(t, err))

	_, err = client.ListSecretVersionIds(t.Context(), &secretsmanager.ListSecretVersionIdsInput{
		SecretId:   aws.String(name),
		MaxResults: aws.Int32(101),
	})
	golden.New(t).Assert(t.Name()+"_max_results_too_large", smErrorOf(t, err))
}

func TestSecretsManager_PutSecretValue_FirstVersion(t *testing.T) {
	client := newSecretsManagerClient(t)
	name := "sm-first-version"

	if _, err := client.CreateSecret(t.Context(), &secretsmanager.CreateSecretInput{Name: aws.String(name)}); err != nil {
		t.Fatal(err)
	}

	smCleanup(t, client, name)

	// The first version becomes current although only AWSPENDING was asked for.
	v1 := smPutValue(t, client, name, "one", "AWSPENDING")

	golden.New(t).Assert(t.Name(), smStages(t, client, name, map[string]string{v1: "v1"}))
}

func TestSecretsManager_StageLabelQuota(t *testing.T) {
	client := newSecretsManagerClient(t)
	ctx := t.Context()
	name := "sm-stage-label-quota"

	v1 := smCreateSecret(t, client, name, "one")

	labels := make([]string, 19)
	for i := range labels {
		labels[i] = fmt.Sprintf("label-%02d", i)
	}

	// AWSCURRENT plus 19 labels fill the quota of 20 across all versions.
	v2 := smPutValue(t, client, name, "two", labels...)
	aliases := map[string]string{v1: "v1", v2: "v2"}

	// The SDK retries LimitExceededException, which only slows a test that
	// expects it.
	once := func(o *secretsmanager.Options) { o.RetryMaxAttempts = 1 }

	_, err := client.PutSecretValue(ctx, &secretsmanager.PutSecretValueInput{
		SecretId:      aws.String(name),
		SecretString:  aws.String("three"),
		VersionStages: []string{"one-too-many"},
	}, once)
	golden.New(t).Assert(t.Name()+"_put", smErrorOf(t, err))

	_, err = client.UpdateSecretVersionStage(ctx, &secretsmanager.UpdateSecretVersionStageInput{
		SecretId:        aws.String(name),
		VersionStage:    aws.String("one-too-many"),
		MoveToVersionId: aws.String(v1),
	}, once)
	golden.New(t).Assert(t.Name()+"_update_stage", smErrorOf(t, err))

	// Moving AWSCURRENT would add AWSPREVIOUS, which is one label too many too.
	_, err = client.UpdateSecret(ctx, &secretsmanager.UpdateSecretInput{
		SecretId: aws.String(name), Description: aws.String("refused"), SecretString: aws.String("three"),
	}, once)
	golden.New(t).Assert(t.Name()+"_update_secret", smErrorOf(t, err))

	_, err = client.UpdateSecretVersionStage(ctx, &secretsmanager.UpdateSecretVersionStageInput{
		SecretId: aws.String(name), VersionStage: aws.String("AWSCURRENT"),
		MoveToVersionId: aws.String(v2), RemoveFromVersionId: aws.String(v1),
	}, once)
	golden.New(t).Assert(t.Name()+"_move_current", smErrorOf(t, err))

	described, err := client.DescribeSecret(ctx, &secretsmanager.DescribeSecretInput{SecretId: aws.String(name)})
	if err != nil {
		t.Fatal(err)
	}

	if described.Description != nil {
		t.Errorf("Description = %q after a refused UpdateSecret", *described.Description)
	}

	// The refused calls changed nothing.
	golden.New(t).Assert(t.Name()+"_stages", smStages(t, client, name, aliases))

	// Moving a label that is already there adds none, so the quota allows it.
	if _, err := client.UpdateSecretVersionStage(ctx, &secretsmanager.UpdateSecretVersionStageInput{
		SecretId: aws.String(name), VersionStage: aws.String(labels[0]),
		MoveToVersionId: aws.String(v1), RemoveFromVersionId: aws.String(v2),
	}, once); err != nil {
		t.Errorf("moving a label at the quota: %v", err)
	}

	versions, err := client.ListSecretVersionIds(ctx, &secretsmanager.ListSecretVersionIdsInput{
		SecretId:          aws.String(name),
		IncludeDeprecated: aws.Bool(true),
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(versions.Versions) != 2 {
		t.Errorf("versions = %d, want 2 after a refused put", len(versions.Versions))
	}
}

func TestSecretsManager_UpdateSecretVersionStage(t *testing.T) {
	client := newSecretsManagerClient(t)
	ctx := t.Context()
	name := "sm-update-version-stage"

	v1 := smCreateSecret(t, client, name, "one")
	v2 := smPutValue(t, client, name, "two")
	aliases := map[string]string{v1: "v1", v2: "v2"}

	golden.New(t).Assert(t.Name()+"_initial", smStages(t, client, name, aliases))

	// Roll back: AWSCURRENT returns to v1 and AWSPREVIOUS goes to v2.
	out, err := client.UpdateSecretVersionStage(ctx, &secretsmanager.UpdateSecretVersionStageInput{
		SecretId:            aws.String(name),
		VersionStage:        aws.String("AWSCURRENT"),
		MoveToVersionId:     aws.String(v1),
		RemoveFromVersionId: aws.String(v2),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ARN", "ResultMetadata")).Assert(t.Name()+"_rollback", out)
	golden.New(t).Assert(t.Name()+"_after_rollback", smStages(t, client, name, aliases))

	current, err := client.GetSecretValue(ctx, &secretsmanager.GetSecretValueInput{SecretId: aws.String(name)})
	if err != nil {
		t.Fatal(err)
	}

	if aws.ToString(current.SecretString) != "one" {
		t.Errorf("current value = %q after the rollback, want one", aws.ToString(current.SecretString))
	}

	// Attach a custom label, then take it off again.
	if _, err := client.UpdateSecretVersionStage(ctx, &secretsmanager.UpdateSecretVersionStageInput{
		SecretId:        aws.String(name),
		VersionStage:    aws.String("blue"),
		MoveToVersionId: aws.String(v2),
	}); err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name()+"_after_attach", smStages(t, client, name, aliases))

	if _, err := client.UpdateSecretVersionStage(ctx, &secretsmanager.UpdateSecretVersionStageInput{
		SecretId:            aws.String(name),
		VersionStage:        aws.String("blue"),
		RemoveFromVersionId: aws.String(v2),
	}); err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name()+"_after_remove", smStages(t, client, name, aliases))
}

func TestSecretsManager_UpdateSecretVersionStage_Errors(t *testing.T) {
	client := newSecretsManagerClient(t)
	ctx := t.Context()
	name := "sm-update-version-stage-errors"

	v1 := smCreateSecret(t, client, name, "one")
	v2 := smPutValue(t, client, name, "two")

	const missingVersion = "11111111-1111-1111-1111-111111111111"

	tests := []struct {
		name  string
		input secretsmanager.UpdateSecretVersionStageInput
	}{
		{
			name: "missing_secret",
			input: secretsmanager.UpdateSecretVersionStageInput{
				SecretId: aws.String("sm-no-such-secret"), VersionStage: aws.String("blue"), MoveToVersionId: aws.String(v1),
			},
		},
		{
			name: "attached_elsewhere_without_remove",
			input: secretsmanager.UpdateSecretVersionStageInput{
				SecretId: aws.String(name), VersionStage: aws.String("AWSCURRENT"), MoveToVersionId: aws.String(v1),
			},
		},
		{
			name: "remove_from_version_without_the_label",
			input: secretsmanager.UpdateSecretVersionStageInput{
				SecretId: aws.String(name), VersionStage: aws.String("AWSCURRENT"), MoveToVersionId: aws.String(v2), RemoveFromVersionId: aws.String(v1),
			},
		},
		{
			name: "unknown_version",
			input: secretsmanager.UpdateSecretVersionStageInput{
				SecretId: aws.String(name), VersionStage: aws.String("blue"), MoveToVersionId: aws.String(missingVersion),
			},
		},
		{
			name: "no_version",
			input: secretsmanager.UpdateSecretVersionStageInput{
				SecretId: aws.String(name), VersionStage: aws.String("blue"),
			},
		},
		{
			name: "short_version_id",
			input: secretsmanager.UpdateSecretVersionStageInput{
				SecretId: aws.String(name), VersionStage: aws.String("blue"), MoveToVersionId: aws.String("short"),
			},
		},
	}

	for _, tt := range tests {
		_, err := client.UpdateSecretVersionStage(ctx, &tt.input)
		golden.New(t).Assert(t.Name()+"_"+tt.name, smErrorOf(t, err))
	}

	// AWSCURRENT can be moved but not taken off.
	_, err := client.UpdateSecretVersionStage(ctx, &secretsmanager.UpdateSecretVersionStageInput{
		SecretId: aws.String(name), VersionStage: aws.String("AWSCURRENT"), RemoveFromVersionId: aws.String(v2),
	})
	golden.New(t).Assert(t.Name()+"_remove_current", smErrorOf(t, err))
	golden.New(t).Assert(t.Name()+"_stages", smStages(t, client, name, map[string]string{v1: "v1", v2: "v2"}))
}

func TestSecretsManager_PutSecretValue_Stages(t *testing.T) {
	client := newSecretsManagerClient(t)
	ctx := t.Context()
	name := "sm-put-value-stages"

	v1 := smCreateSecret(t, client, name, "one")

	// A pending version leaves AWSCURRENT where it is.
	pending, err := client.PutSecretValue(ctx, &secretsmanager.PutSecretValueInput{
		SecretId:      aws.String(name),
		SecretString:  aws.String("two"),
		VersionStages: []string{"AWSPENDING"},
	})
	if err != nil {
		t.Fatal(err)
	}

	v2 := aws.ToString(pending.VersionId)
	aliases := map[string]string{v1: "v1", v2: "v2"}

	golden.New(t, golden.WithIgnoreFields("ARN", "VersionId", "ResultMetadata")).Assert(t.Name()+"_pending", pending)
	golden.New(t).Assert(t.Name()+"_after_pending", smStages(t, client, name, aliases))

	got, err := client.GetSecretValue(ctx, &secretsmanager.GetSecretValueInput{SecretId: aws.String(name), VersionStage: aws.String("AWSPENDING")})
	if err != nil {
		t.Fatal(err)
	}

	if aws.ToString(got.SecretString) != "two" || aws.ToString(got.VersionId) != v2 {
		t.Errorf("AWSPENDING = %q (%s), want two (%s)", aws.ToString(got.SecretString), aws.ToString(got.VersionId), v2)
	}

	// The same token with the same value is a no-op; a different value is refused.
	again, err := client.PutSecretValue(ctx, &secretsmanager.PutSecretValueInput{
		SecretId:           aws.String(name),
		ClientRequestToken: aws.String(v2),
		SecretString:       aws.String("two"),
	})
	if err != nil {
		t.Fatal(err)
	}

	if aws.ToString(again.VersionId) != v2 {
		t.Errorf("idempotent put created version %s, want %s", aws.ToString(again.VersionId), v2)
	}

	golden.New(t).Assert(t.Name()+"_after_idempotent_put", smStages(t, client, name, aliases))

	_, err = client.PutSecretValue(ctx, &secretsmanager.PutSecretValueInput{
		SecretId:           aws.String(name),
		ClientRequestToken: aws.String(v2),
		SecretString:       aws.String("different"),
	})
	golden.New(t).Assert(t.Name()+"_conflicting_value", smErrorOf(t, err))
}

func TestSecretsManager_PutSecretValue_Errors(t *testing.T) {
	client := newSecretsManagerClient(t)
	ctx := t.Context()
	name := "sm-put-value-errors"

	smCreateSecret(t, client, name, "one")

	_, err := client.PutSecretValue(ctx, &secretsmanager.PutSecretValueInput{
		SecretId: aws.String("sm-no-such-secret"), SecretString: aws.String("x"),
	})
	golden.New(t).Assert(t.Name()+"_missing_secret", smErrorOf(t, err))

	_, err = client.PutSecretValue(ctx, &secretsmanager.PutSecretValueInput{
		SecretId: aws.String(name), SecretString: aws.String("x"), ClientRequestToken: aws.String("short"),
	})
	golden.New(t).Assert(t.Name()+"_short_token", smErrorOf(t, err))

	_, err = client.PutSecretValue(ctx, &secretsmanager.PutSecretValueInput{
		SecretId: aws.String(name), SecretString: aws.String("x"), SecretBinary: []byte("y"),
	})
	golden.New(t).Assert(t.Name()+"_string_and_binary", smErrorOf(t, err))

	_, err = client.PutSecretValue(ctx, &secretsmanager.PutSecretValueInput{SecretId: aws.String(name)})
	golden.New(t).Assert(t.Name()+"_no_value", smErrorOf(t, err))
}

func TestSecretsManager_GetSecretValue_VersionSelectors(t *testing.T) {
	client := newSecretsManagerClient(t)
	ctx := t.Context()
	name := "sm-get-value-selectors"

	v1 := smCreateSecret(t, client, name, "one")
	smPutValue(t, client, name, "two")

	// A version ID and a label must agree.
	_, err := client.GetSecretValue(ctx, &secretsmanager.GetSecretValueInput{
		SecretId: aws.String(name), VersionId: aws.String(v1), VersionStage: aws.String("AWSCURRENT"),
	})
	golden.New(t).Assert(t.Name()+"_disagreeing", smErrorOf(t, err))

	out, err := client.GetSecretValue(ctx, &secretsmanager.GetSecretValueInput{
		SecretId: aws.String(name), VersionId: aws.String(v1), VersionStage: aws.String("AWSPREVIOUS"),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ARN", "CreatedDate", "VersionId", "ResultMetadata")).Assert(t.Name()+"_agreeing", out)

	_, err = client.GetSecretValue(ctx, &secretsmanager.GetSecretValueInput{SecretId: aws.String(name), VersionStage: aws.String("nope")})
	golden.New(t).Assert(t.Name()+"_unknown_label", smErrorOf(t, err))
}
