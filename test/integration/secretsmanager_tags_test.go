//go:build integration

package integration

import (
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

	// TagResource adds to the tags the secret has.
	for _, key := range []string{"first", "second"} {
		if _, err := client.TagResource(ctx, &secretsmanager.TagResourceInput{
			SecretId: aws.String(name), Tags: []types.Tag{{Key: aws.String(key), Value: aws.String("v")}},
		}); err != nil {
			t.Fatal(err)
		}
	}

	if tags := smTagsOf(t, client, name); len(tags) != 2 {
		t.Errorf("tags after adding two one at a time = %d, want 2", len(tags))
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
			_, err := client.TagResource(ctx, &secretsmanager.TagResourceInput{SecretId: aws.String(name), Tags: []types.Tag{tag("AWS:owner", "x")}})

			return err
		}},
		{"duplicate_keys", func() error {
			_, err := client.TagResource(ctx, &secretsmanager.TagResourceInput{SecretId: aws.String(name), Tags: []types.Tag{tag("a", "1"), tag("a", "2")}})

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

	_, err := client.CreateSecret(ctx, &secretsmanager.CreateSecretInput{
		Name:         aws.String("sm-create-invalid-tags"),
		SecretString: aws.String("value"),
		Tags:         []types.Tag{tag("aws:reserved", "x")},
	})
	golden.New(t).Assert(t.Name()+"_create_with_reserved_prefix", smErrorOf(t, err))
}
