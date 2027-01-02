//go:build integration

package integration

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager/types"
	"github.com/sivchari/golden"
)

// smWide is a character of two bytes, so that limits counted in bytes differ
// from limits counted in characters.
const smWide = "é"

// smPaddedPolicy returns a resource policy of length characters.
func smPaddedPolicy(length int) string {
	const (
		head = `{"Statement":{"Effect":"Deny","Principal":"*","Action":"*","Resource":"*","Sid":"`
		tail = `"}}`
	)

	return head + strings.Repeat(smWide, length-len(head)-len(tail)) + tail
}

// smTags returns count tags with distinct keys.
func smTags(count int) []types.Tag {
	tags := make([]types.Tag, count)
	for i := range tags {
		tags[i] = types.Tag{Key: aws.String(fmt.Sprintf("key-%02d", i)), Value: aws.String("v")}
	}

	return tags
}

func TestSecretsManager_AcceptedAtTheLimit(t *testing.T) {
	client := newSecretsManagerClient(t)
	ctx := t.Context()
	name := "sm-limit/Az09_+=.@-" + strings.Repeat("n", 512-len("sm-limit/Az09_+=.@-"))
	tags := smTags(50)
	tags[0] = types.Tag{Key: aws.String(strings.Repeat(smWide, 128)), Value: aws.String(strings.Repeat(smWide, 256))}
	tags[1].Value = aws.String("")

	if _, err := client.CreateSecret(ctx, &secretsmanager.CreateSecretInput{
		Name:         aws.String(name),
		Description:  aws.String(strings.Repeat(smWide, 2048)),
		SecretString: aws.String(strings.Repeat(smWide, 65536)),
		Tags:         tags,
	}); err != nil {
		t.Fatal(err)
	}

	smCleanup(t, client, name)

	if _, err := client.PutSecretValue(ctx, &secretsmanager.PutSecretValueInput{
		SecretId: aws.String(name), SecretBinary: make([]byte, 65536), VersionStages: []string{strings.Repeat(smWide, 256)},
	}); err != nil {
		t.Error(err)
	}

	if _, err := client.PutResourcePolicy(ctx, &secretsmanager.PutResourcePolicyInput{
		SecretId: aws.String(name), ResourcePolicy: aws.String(smPaddedPolicy(20480)),
	}); err != nil {
		t.Error(err)
	}
}

func TestSecretsManager_RefusedBeyondTheLimit(t *testing.T) {
	client := newSecretsManagerClient(t)
	ctx := t.Context()
	name := "sm-beyond-limit"
	version := smCreateSecret(t, client, name, "value")

	create := func(in secretsmanager.CreateSecretInput) error {
		if in.Name == nil {
			in.Name = aws.String("sm-beyond-limit-created")
		}

		_, err := client.CreateSecret(ctx, &in)

		return err
	}
	update := func(in secretsmanager.UpdateSecretInput) error {
		in.SecretId = aws.String(name)
		_, err := client.UpdateSecret(ctx, &in)

		return err
	}
	put := func(in secretsmanager.PutSecretValueInput) error {
		in.SecretId = aws.String(name)
		_, err := client.PutSecretValue(ctx, &in)

		return err
	}
	tag := func(tags ...types.Tag) error {
		_, err := client.TagResource(ctx, &secretsmanager.TagResourceInput{SecretId: aws.String(name), Tags: tags})

		return err
	}
	pair := func(key, value string) types.Tag { return types.Tag{Key: aws.String(key), Value: aws.String(value)} }

	description := aws.String(strings.Repeat("d", 2049))
	kmsKeyID := aws.String(strings.Repeat("k", 2049))
	value := aws.String(strings.Repeat("v", 65537))
	label := strings.Repeat(smWide, 257)

	_, moveLabel := client.UpdateSecretVersionStage(ctx, &secretsmanager.UpdateSecretVersionStageInput{
		SecretId: aws.String(name), VersionStage: aws.String(label), MoveToVersionId: aws.String(version),
	})
	_, getLongID := client.DescribeSecret(ctx, &secretsmanager.DescribeSecretInput{SecretId: aws.String(strings.Repeat("i", 2049))})
	_, replicaKey := client.ReplicateSecretToRegions(ctx, &secretsmanager.ReplicateSecretToRegionsInput{
		SecretId: aws.String(name), AddReplicaRegions: []types.ReplicaRegionType{{Region: aws.String("eu-west-1"), KmsKeyId: kmsKeyID}},
	})

	const full = "sm-beyond-limit-tags"

	if _, err := client.CreateSecret(ctx, &secretsmanager.CreateSecretInput{Name: aws.String(full), Tags: smTags(50)}); err != nil {
		t.Fatal(err)
	}

	smCleanup(t, client, full)

	_, oneMoreTag := client.TagResource(ctx, &secretsmanager.TagResourceInput{SecretId: aws.String(full), Tags: []types.Tag{pair("one-more", "v")}})

	search := func(filters ...types.Filter) error {
		_, err := client.ListSecrets(ctx, &secretsmanager.ListSecretsInput{Filters: filters})

		return err
	}
	named := types.Filter{Key: types.FilterNameStringTypeName, Values: []string{name}}
	_, longSchedule := client.RotateSecret(ctx, &secretsmanager.RotateSecretInput{
		SecretId:          aws.String(name),
		RotationLambdaARN: aws.String("arn:aws:lambda:us-east-1:000000000000:function:sm-rotation"),
		RotateImmediately: aws.Bool(false),
		// Valid but for its length.
		RotationRules: &types.RotationRulesType{ScheduleExpression: aws.String("rate(" + strings.Repeat("0", 250) + "2 days)")},
	})

	for label, err := range map[string]error{
		"schedule length":      longSchedule,
		"filter count":         search(slices.Repeat([]types.Filter{named}, 11)...),
		"filter values":        search(types.Filter{Key: types.FilterNameStringTypeName, Values: slices.Repeat([]string{name}, 11)}),
		"secret id":            getLongID,
		"name":                 create(secretsmanager.CreateSecretInput{Name: aws.String(strings.Repeat("n", 513))}),
		"name with a space":    create(secretsmanager.CreateSecretInput{Name: aws.String("my secret")}),
		"name with a colon":    create(secretsmanager.CreateSecretInput{Name: aws.String("a:b")}),
		"name beyond ASCII":    create(secretsmanager.CreateSecretInput{Name: aws.String(smWide)}),
		"short token":          create(secretsmanager.CreateSecretInput{ClientRequestToken: aws.String("short")}),
		"long token":           create(secretsmanager.CreateSecretInput{ClientRequestToken: aws.String(strings.Repeat("t", 65))}),
		"short update token":   update(secretsmanager.UpdateSecretInput{ClientRequestToken: aws.String("short")}),
		"empty name":           create(secretsmanager.CreateSecretInput{Name: aws.String("")}),
		"empty staging label":  put(secretsmanager.PutSecretValueInput{SecretString: aws.String("s"), VersionStages: []string{""}}),
		"tags in total":        oneMoreTag,
		"description":          create(secretsmanager.CreateSecretInput{Description: description}),
		"KMS key":              create(secretsmanager.CreateSecretInput{KmsKeyId: kmsKeyID}),
		"string value":         create(secretsmanager.CreateSecretInput{SecretString: value}),
		"string and binary":    create(secretsmanager.CreateSecretInput{SecretString: aws.String("s"), SecretBinary: []byte("b")}),
		"updated description":  update(secretsmanager.UpdateSecretInput{Description: description}),
		"updated KMS key":      update(secretsmanager.UpdateSecretInput{KmsKeyId: kmsKeyID}),
		"updated string value": update(secretsmanager.UpdateSecretInput{SecretString: value}),
		"updated to both":      update(secretsmanager.UpdateSecretInput{SecretString: aws.String("s"), SecretBinary: []byte("b")}),
		"put binary value":     put(secretsmanager.PutSecretValueInput{SecretBinary: make([]byte, 65537)}),
		"staging label":        put(secretsmanager.PutSecretValueInput{SecretString: aws.String("s"), VersionStages: []string{label}}),
		"labels of one put":    put(secretsmanager.PutSecretValueInput{SecretString: aws.String("s"), VersionStages: strings.Fields(strings.Repeat("l ", 21))}),
		"moved staging label":  moveLabel,
		"replica KMS key":      replicaKey,
		"tag count":            tag(smTags(51)...),
		"empty tag key":        tag(pair("", "v")),
		"tag key":              tag(pair(strings.Repeat(smWide, 129), "v")),
		"tag value":            tag(pair("k", strings.Repeat("v", 257))),
	} {
		if got := smErrorOf(t, err); got.Code != "InvalidParameterException" {
			t.Errorf("%s: %s: %s", label, got.Code, got.Message)
		}
	}

	_, err := client.CreateSecret(ctx, &secretsmanager.CreateSecretInput{Name: aws.String("repro!a")})
	golden.New(t).Assert(t.Name()+"_name_message", smErrorOf(t, err))

	// Nothing was created on the way.
	_, err = client.DescribeSecret(ctx, &secretsmanager.DescribeSecretInput{SecretId: aws.String("sm-beyond-limit-created")})
	golden.New(t).Assert(t.Name()+"_nothing_created", smErrorOf(t, err))
}
