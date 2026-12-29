//go:build integration

package integration

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/lambda"
	lambdatypes "github.com/aws/aws-sdk-go-v2/service/lambda/types"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager/types"
	"github.com/sivchari/golden"
)

// smRotationTimeout bounds how long a test waits for a background rotation.
const smRotationTimeout = 30 * time.Second

// startRotationFunction creates functionName in kumo and serves it with the
// real rotation handler (test/rotationhandler) over the Lambda Runtime API. It
// returns the function ARN once the handler is serving.
func startRotationFunction(t *testing.T, client *lambda.Client, functionName string) string {
	t.Helper()

	ctx := t.Context()

	bin := filepath.Join(t.TempDir(), "rotationhandler")

	build := exec.CommandContext(ctx, "go", "build", "-o", bin, "./rotationhandler")
	build.Dir = ".."

	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build rotation handler: %v\n%s", err, out)
	}

	created, err := client.CreateFunction(ctx, &lambda.CreateFunctionInput{
		FunctionName: aws.String(functionName),
		Runtime:      lambdatypes.RuntimeProvidedal2,
		Role:         aws.String("arn:aws:iam::000000000000:role/test-role"),
		Handler:      aws.String("bootstrap"),
		Code:         &lambdatypes.FunctionCode{ZipFile: []byte("fake")},
		Timeout:      aws.Int32(60),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteFunction(context.Background(), &lambda.DeleteFunctionInput{FunctionName: aws.String(functionName)})
	})

	handler := exec.CommandContext(ctx, bin)
	handler.Env = append(os.Environ(),
		"AWS_LAMBDA_RUNTIME_API="+lambdaRuntimeAPIHost+"/_runtime/"+functionName,
		"KUMO_TEST_ENDPOINT="+testEndpoint(),
	)

	if err := handler.Start(); err != nil {
		t.Fatalf("start rotation handler: %v", err)
	}

	t.Cleanup(func() { _ = handler.Process.Kill() })

	// A call without a Step makes the handler answer "ready", which also
	// registers it with kumo so the rotation steps reach it.
	invokeUntilServed(t, client, functionName)

	return aws.ToString(created.FunctionArn)
}

// smWaitRotated waits for a rotation to record LastRotatedDate.
func smWaitRotated(t *testing.T, client *secretsmanager.Client, name string) *secretsmanager.DescribeSecretOutput {
	t.Helper()

	var out *secretsmanager.DescribeSecretOutput

	smEventually(t, smRotationTimeout, "the rotation of "+name+" to complete", func() bool {
		described, err := client.DescribeSecret(t.Context(), &secretsmanager.DescribeSecretInput{SecretId: aws.String(name)})
		if err != nil {
			t.Fatal(err)
		}

		out = described

		return described.LastRotatedDate != nil
	})

	return out
}

func TestSecretsManager_RotateSecret(t *testing.T) {
	client := newSecretsManagerClient(t)
	lambdaClient := newLambdaClient(t)
	ctx := t.Context()
	name := "sm-rotate"

	v1 := smCreateSecret(t, client, name, "initial-password")
	functionARN := startRotationFunction(t, lambdaClient, "sm-rotate-fn")

	const token = "0f9c1c2e-5b7a-4d3e-9a10-6c2f0d8b4e11"

	rotated, err := client.RotateSecret(ctx, &secretsmanager.RotateSecretInput{
		SecretId:           aws.String(name),
		ClientRequestToken: aws.String(token),
		RotationLambdaARN:  aws.String(functionARN),
		RotationRules:      &types.RotationRulesType{AutomaticallyAfterDays: aws.Int64(7)},
	})
	if err != nil {
		t.Fatal(err)
	}

	// The token names the version the rotation creates.
	v2 := aws.ToString(rotated.VersionId)
	if v2 != token {
		t.Errorf("VersionId = %s, want the request token", v2)
	}

	aliases := map[string]string{v1: "v1", v2: "v2"}

	golden.New(t, golden.WithIgnoreFields("ARN", "VersionId", "ResultMetadata")).Assert(t.Name()+"_rotate", rotated)

	described := smWaitRotated(t, client, name)

	golden.New(t, golden.WithIgnoreFields(
		"ARN", "CreatedDate", "LastChangedDate", "LastRotatedDate", "NextRotationDate", "LastAccessedDate",
		"VersionIdsToStages", "ResultMetadata",
	)).Assert(t.Name()+"_described", described)

	// The function moved AWSCURRENT to the new version, so AWSPREVIOUS went to
	// the old one and AWSPENDING stayed on the version that was rotated in.
	golden.New(t).Assert(t.Name()+"_stages", smStages(t, client, name, aliases))

	current, err := client.GetSecretValue(ctx, &secretsmanager.GetSecretValueInput{SecretId: aws.String(name)})
	if err != nil {
		t.Fatal(err)
	}

	if aws.ToString(current.VersionId) != v2 || aws.ToString(current.SecretString) == "initial-password" || aws.ToString(current.SecretString) == "" {
		t.Errorf("current = %s %q, want the new version %s holding a generated value", aws.ToString(current.VersionId), aws.ToString(current.SecretString), v2)
	}

	previous, err := client.GetSecretValue(ctx, &secretsmanager.GetSecretValueInput{SecretId: aws.String(name), VersionStage: aws.String("AWSPREVIOUS")})
	if err != nil {
		t.Fatal(err)
	}

	if aws.ToString(previous.SecretString) != "initial-password" {
		t.Errorf("previous value = %q, want initial-password", aws.ToString(previous.SecretString))
	}

	// LastRotatedDate is when the rotation finished, and the next one is a week out.
	if described.NextRotationDate == nil || described.NextRotationDate.Sub(*described.LastRotatedDate) < 6*24*time.Hour {
		t.Errorf("NextRotationDate = %v after LastRotatedDate %v, want about 7 days later", described.NextRotationDate, described.LastRotatedDate)
	}

	// ListSecrets reports the same rotation state.
	list, err := client.ListSecrets(ctx, &secretsmanager.ListSecretsInput{
		Filters: []types.Filter{{Key: types.FilterNameStringTypeName, Values: []string{name}}},
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(list.SecretList) != 1 || !aws.ToBool(list.SecretList[0].RotationEnabled) || list.SecretList[0].LastRotatedDate == nil {
		t.Fatalf("ListSecrets rotation state = %+v, want enabled with LastRotatedDate", list.SecretList)
	}

	entry := list.SecretList[0]
	if aws.ToString(entry.RotationLambdaARN) != functionARN || entry.RotationRules == nil ||
		aws.ToInt64(entry.RotationRules.AutomaticallyAfterDays) != 7 || entry.NextRotationDate == nil {
		t.Errorf("ListSecrets rotation settings = %s %+v %v", aws.ToString(entry.RotationLambdaARN), entry.RotationRules, entry.NextRotationDate)
	}

	// The AWSPENDING label the function left on the current version does not
	// hold up the next rotation.
	if _, err := client.RotateSecret(ctx, &secretsmanager.RotateSecretInput{SecretId: aws.String(name)}); err != nil {
		t.Fatal(err)
	}

	smEventually(t, smRotationTimeout, "the second rotation of "+name, func() bool {
		return aws.ToString(smValue(t, client, &secretsmanager.GetSecretValueInput{SecretId: aws.String(name)}).VersionId) != v2
	})
}

func TestSecretsManager_RotateSecret_ConfigurationTest(t *testing.T) {
	client := newSecretsManagerClient(t)
	lambdaClient := newLambdaClient(t)
	name := "sm-rotate-config-test"

	v1 := smCreateSecret(t, client, name, "initial-password")
	functionARN := startRotationFunction(t, lambdaClient, "sm-rotate-config-test-fn")

	// RotateImmediately=false only runs testSecret against a temporary AWSPENDING version.
	out, err := client.RotateSecret(t.Context(), &secretsmanager.RotateSecretInput{
		SecretId:          aws.String(name),
		RotationLambdaARN: aws.String(functionARN),
		RotateImmediately: aws.Bool(false),
		RotationRules: &types.RotationRulesType{
			ScheduleExpression: aws.String("cron(0 4 * * ? *)"),
			Duration:           aws.String("2h"),
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	aliases := map[string]string{v1: "v1", aws.ToString(out.VersionId): "temporary"}

	smEventually(t, smRotationTimeout, "the temporary version to be removed", func() bool {
		described, err := client.DescribeSecret(t.Context(), &secretsmanager.DescribeSecretInput{SecretId: aws.String(name)})
		if err != nil {
			t.Fatal(err)
		}

		return len(described.VersionIdsToStages) == 1
	})

	golden.New(t).Assert(t.Name()+"_stages", smStages(t, client, name, aliases))

	described, err := client.DescribeSecret(t.Context(), &secretsmanager.DescribeSecretInput{SecretId: aws.String(name)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields(
		"ARN", "CreatedDate", "LastChangedDate", "NextRotationDate", "LastAccessedDate", "VersionIdsToStages", "ResultMetadata",
	)).Assert(t.Name()+"_described", described)

	if described.LastRotatedDate != nil {
		t.Errorf("LastRotatedDate = %v after a configuration test, want none", described.LastRotatedDate)
	}

	// The schedule is the next 04:00 UTC.
	if next := described.NextRotationDate; next == nil || next.UTC().Hour() != 4 || next.UTC().Minute() != 0 || !next.After(time.Now()) {
		t.Errorf("NextRotationDate = %v, want an upcoming 04:00 UTC", next)
	}

	// The value is untouched.
	got, err := client.GetSecretValue(t.Context(), &secretsmanager.GetSecretValueInput{SecretId: aws.String(name)})
	if err != nil {
		t.Fatal(err)
	}

	if aws.ToString(got.SecretString) != "initial-password" {
		t.Errorf("value = %q after a configuration test, want initial-password", aws.ToString(got.SecretString))
	}
}

func TestSecretsManager_RotateSecret_Errors(t *testing.T) {
	client := newSecretsManagerClient(t)
	ctx := t.Context()
	name := "sm-rotate-errors"

	smCreateSecret(t, client, name, "value")

	const unservedFunction = "arn:aws:lambda:us-east-1:000000000000:function:sm-rotate-unserved"

	rotate := func(in *secretsmanager.RotateSecretInput) error {
		in.SecretId = aws.String(name)
		_, err := client.RotateSecret(ctx, in)

		return err
	}

	_, err := client.RotateSecret(ctx, &secretsmanager.RotateSecretInput{
		SecretId: aws.String("sm-no-such-secret"), RotationLambdaARN: aws.String(unservedFunction),
	})
	golden.New(t).Assert(t.Name()+"_missing_secret", smErrorOf(t, err))

	golden.New(t).Assert(t.Name()+"_no_lambda", smErrorOf(t, rotate(&secretsmanager.RotateSecretInput{})))

	// TestValidateRotationRules_Limits covers the rules that are refused.
	golden.New(t).Assert(t.Name()+"_bad_schedule", smErrorOf(t, rotate(&secretsmanager.RotateSecretInput{
		RotationLambdaARN: aws.String(unservedFunction),
		RotationRules:     &types.RotationRulesType{ScheduleExpression: aws.String("cron(30 4 * * ? *)")},
	})))

	golden.New(t).Assert(t.Name()+"_not_an_arn", smErrorOf(t, rotate(&secretsmanager.RotateSecretInput{
		RotationLambdaARN: aws.String("sm-rotate-errors-function"),
	})))

	golden.New(t).Assert(t.Name()+"_function_in_another_region", smErrorOf(t, rotate(&secretsmanager.RotateSecretInput{
		RotationLambdaARN: aws.String("arn:aws:lambda:eu-west-1:000000000000:function:sm-rotate-errors-fn"),
	})))

	golden.New(t).Assert(t.Name()+"_short_token", smErrorOf(t, rotate(&secretsmanager.RotateSecretInput{
		RotationLambdaARN: aws.String(unservedFunction), ClientRequestToken: aws.String("short"),
	})))

	golden.New(t).Assert(t.Name()+"_external_rotation", smErrorOf(t, rotate(&secretsmanager.RotateSecretInput{
		ExternalSecretRotationRoleArn: aws.String("arn:aws:iam::000000000000:role/partner"),
	})))
}

func TestSecretsManager_RotateSecret_PreviousRotationOutstanding(t *testing.T) {
	client := newSecretsManagerClient(t)
	ctx := t.Context()
	name := "sm-rotate-outstanding"

	smCreateSecret(t, client, name, "value")

	// No handler serves this function, so the rotation fails at createSecret and
	// leaves its AWSPENDING version behind.
	const unservedFunction = "arn:aws:lambda:us-east-1:000000000000:function:sm-rotate-outstanding-fn"

	first, err := client.RotateSecret(ctx, &secretsmanager.RotateSecretInput{
		SecretId:           aws.String(name),
		RotationLambdaARN:  aws.String(unservedFunction),
		ClientRequestToken: aws.String("aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"),
	})
	if err != nil {
		t.Fatal(err)
	}

	aliases := map[string]string{}

	described, err := client.DescribeSecret(ctx, &secretsmanager.DescribeSecretInput{SecretId: aws.String(name)})
	if err != nil {
		t.Fatal(err)
	}

	for id, stages := range described.VersionIdsToStages {
		if len(stages) == 1 && stages[0] == "AWSCURRENT" {
			aliases[id] = "current"
		}
	}

	aliases[aws.ToString(first.VersionId)] = "pending"

	golden.New(t).Assert(t.Name()+"_stages", smStages(t, client, name, aliases))

	// An empty AWSPENDING version has no value to read.
	_, err = client.GetSecretValue(ctx, &secretsmanager.GetSecretValueInput{SecretId: aws.String(name), VersionStage: aws.String("AWSPENDING")})
	golden.New(t).Assert(t.Name()+"_read_pending", smErrorOf(t, err))

	// ListSecretVersionIds only lists versions that hold a value.
	versions, err := client.ListSecretVersionIds(ctx, &secretsmanager.ListSecretVersionIdsInput{SecretId: aws.String(name), IncludeDeprecated: aws.Bool(true)})
	if err != nil {
		t.Fatal(err)
	}

	if len(versions.Versions) != 1 {
		t.Errorf("ListSecretVersionIds returned %d versions, want only the current one", len(versions.Versions))
	}

	// A different rotation is refused while the previous one is outstanding.
	_, err = client.RotateSecret(ctx, &secretsmanager.RotateSecretInput{
		SecretId:           aws.String(name),
		RotationLambdaARN:  aws.String(unservedFunction),
		ClientRequestToken: aws.String("bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb"),
	})
	golden.New(t).Assert(t.Name()+"_second_rotation", smErrorOf(t, err))

	// Retrying with the outstanding token is allowed.
	retry, err := client.RotateSecret(ctx, &secretsmanager.RotateSecretInput{
		SecretId:           aws.String(name),
		ClientRequestToken: first.VersionId,
	})
	if err != nil {
		t.Fatal(err)
	}

	if aws.ToString(retry.VersionId) != aws.ToString(first.VersionId) {
		t.Errorf("retry VersionId = %s, want %s", aws.ToString(retry.VersionId), aws.ToString(first.VersionId))
	}

	// Rotation does not start on a secret scheduled for deletion.
	if _, err := client.DeleteSecret(ctx, &secretsmanager.DeleteSecretInput{SecretId: aws.String(name), RecoveryWindowInDays: aws.Int64(7)}); err != nil {
		t.Fatal(err)
	}

	_, err = client.RotateSecret(ctx, &secretsmanager.RotateSecretInput{SecretId: aws.String(name)})
	golden.New(t).Assert(t.Name()+"_while_deleted", smErrorOf(t, err))
}

func TestSecretsManager_CancelRotateSecret(t *testing.T) {
	client := newSecretsManagerClient(t)
	ctx := t.Context()
	name := "sm-cancel-rotate"

	smCreateSecret(t, client, name, "value")

	const unservedFunction = "arn:aws:lambda:us-east-1:000000000000:function:sm-cancel-rotate-fn"

	// Rotation is configured but not started, so nothing is left pending.
	if _, err := client.RotateSecret(ctx, &secretsmanager.RotateSecretInput{
		SecretId:          aws.String(name),
		RotationLambdaARN: aws.String(unservedFunction),
		RotateImmediately: aws.Bool(false),
		RotationRules:     &types.RotationRulesType{AutomaticallyAfterDays: aws.Int64(30)},
	}); err != nil {
		t.Fatal(err)
	}

	// The configuration test refuses another rotation until it has removed its
	// temporary version.
	smEventually(t, smRotationTimeout, "the configuration test of "+name+" to end", func() bool {
		described, err := client.DescribeSecret(ctx, &secretsmanager.DescribeSecretInput{SecretId: aws.String(name)})
		if err != nil {
			t.Fatal(err)
		}

		return len(described.VersionIdsToStages) == 1
	})

	// A RotateSecret without rules keeps the schedule.
	if _, err := client.RotateSecret(ctx, &secretsmanager.RotateSecretInput{
		SecretId: aws.String(name), RotateImmediately: aws.Bool(false),
	}); err != nil {
		t.Fatal(err)
	}

	enabled, err := client.DescribeSecret(ctx, &secretsmanager.DescribeSecretInput{SecretId: aws.String(name)})
	if err != nil {
		t.Fatal(err)
	}

	if !aws.ToBool(enabled.RotationEnabled) || enabled.NextRotationDate == nil ||
		enabled.RotationRules == nil || aws.ToInt64(enabled.RotationRules.AutomaticallyAfterDays) != 30 {
		t.Fatalf("after RotateSecret: enabled %v, next %v, rules %+v", enabled.RotationEnabled, enabled.NextRotationDate, enabled.RotationRules)
	}

	out, err := client.CancelRotateSecret(ctx, &secretsmanager.CancelRotateSecretInput{SecretId: aws.String(name)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ARN", "VersionId", "ResultMetadata")).Assert(t.Name()+"_cancel", out)

	cancelled, err := client.DescribeSecret(ctx, &secretsmanager.DescribeSecretInput{SecretId: aws.String(name)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields(
		"ARN", "CreatedDate", "LastChangedDate", "LastAccessedDate", "VersionIdsToStages", "ResultMetadata",
	)).Assert(t.Name()+"_described", cancelled)

	if cancelled.NextRotationDate != nil {
		t.Errorf("NextRotationDate = %v after CancelRotateSecret, want none", cancelled.NextRotationDate)
	}

	// A new value does not put a cancelled rotation back on a schedule.
	smPutValue(t, client, name, "after cancel")

	if put, err := client.DescribeSecret(ctx, &secretsmanager.DescribeSecretInput{SecretId: aws.String(name)}); err != nil {
		t.Fatal(err)
	} else if put.NextRotationDate != nil {
		t.Errorf("NextRotationDate = %v after a put on a cancelled rotation, want none", put.NextRotationDate)
	}

	// Cancelling again, with nothing to cancel, still succeeds.
	if _, err := client.CancelRotateSecret(ctx, &secretsmanager.CancelRotateSecretInput{SecretId: aws.String(name)}); err != nil {
		t.Errorf("second CancelRotateSecret: %v", err)
	}
}

func TestSecretsManager_CancelRotateSecret_Errors(t *testing.T) {
	client := newSecretsManagerClient(t)
	ctx := t.Context()
	name := "sm-cancel-rotate-errors"

	smCreateSecret(t, client, name, "value")

	_, err := client.CancelRotateSecret(ctx, &secretsmanager.CancelRotateSecretInput{SecretId: aws.String("sm-no-such-secret")})
	golden.New(t).Assert(t.Name()+"_missing_secret", smErrorOf(t, err))

	if _, err := client.DeleteSecret(ctx, &secretsmanager.DeleteSecretInput{SecretId: aws.String(name), RecoveryWindowInDays: aws.Int64(7)}); err != nil {
		t.Fatal(err)
	}

	_, err = client.CancelRotateSecret(ctx, &secretsmanager.CancelRotateSecretInput{SecretId: aws.String(name)})
	golden.New(t).Assert(t.Name()+"_while_deleted", smErrorOf(t, err))
}
