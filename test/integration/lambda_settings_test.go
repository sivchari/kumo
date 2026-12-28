//go:build integration

package integration

import (
	"context"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/lambda"
	"github.com/aws/aws-sdk-go-v2/service/lambda/types"
	"github.com/sivchari/golden"
)

// The settings kumo keeps without acting on them are returned as given, by the
// function and its version, changed by an update, kept by one that leaves them
// out and removed by one that gives them empty. kumo does not check which of
// them go together.
func TestLambda_FunctionSettings(t *testing.T) {
	client := newLambdaClient(t)
	ctx := t.Context()
	name := aws.String("test-function-settings")
	assert := golden.New(t, golden.WithIgnoreFields("ResultMetadata", "RevisionId", "LastModified"))

	created, err := client.CreateFunction(ctx, &lambda.CreateFunctionInput{
		FunctionName: name,
		Runtime:      types.RuntimeJava21,
		Role:         aws.String("arn:aws:iam::000000000000:role/test-role"),
		Handler:      aws.String("index.handler"),
		Code:         &types.FunctionCode{ZipFile: []byte("fake-zip-content")},
		Layers:       []string{"arn:aws:lambda:us-east-1:000000000000:layer:shared:1"},
		VpcConfig: &types.VpcConfig{
			SubnetIds:        []string{"subnet-1"},
			SecurityGroupIds: []string{"sg-1"},
		},
		TracingConfig:    &types.TracingConfig{Mode: types.TracingModeActive},
		DeadLetterConfig: &types.DeadLetterConfig{TargetArn: aws.String("arn:aws:sqs:us-east-1:000000000000:dead")},
		EphemeralStorage: &types.EphemeralStorage{Size: aws.Int32(1024)},
		LoggingConfig:    &types.LoggingConfig{LogFormat: types.LogFormatJson, ApplicationLogLevel: types.ApplicationLogLevelDebug},
		ImageConfig:      &types.ImageConfig{Command: []string{"app.handler"}},
		KMSKeyArn:        aws.String("arn:aws:kms:us-east-1:000000000000:key/settings"),
		SnapStart:        &types.SnapStart{ApplyOn: types.SnapStartApplyOnPublishedVersions},
		FileSystemConfigs: []types.FileSystemConfig{{
			Arn:            aws.String("arn:aws:elasticfilesystem:us-east-1:000000000000:access-point/fsap-1"),
			LocalMountPath: aws.String("/mnt/data"),
		}},
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteFunction(context.Background(), &lambda.DeleteFunctionInput{FunctionName: name})
	})

	assert.Assert(t.Name()+"_create", created)

	if _, err := client.PublishVersion(ctx, &lambda.PublishVersionInput{FunctionName: name}); err != nil {
		t.Fatal(err)
	}

	versions, err := client.ListVersionsByFunction(ctx, &lambda.ListVersionsByFunctionInput{FunctionName: name})
	if err != nil {
		t.Fatal(err)
	}

	assert.Assert(t.Name()+"_versions", versions)

	update := func(step string, input *lambda.UpdateFunctionConfigurationInput) {
		input.FunctionName = name

		if _, err := client.UpdateFunctionConfiguration(ctx, input); err != nil {
			t.Fatalf("%s: %v", step, err)
		}

		got, err := client.GetFunctionConfiguration(ctx, &lambda.GetFunctionConfigurationInput{FunctionName: name})
		if err != nil {
			t.Fatalf("%s: %v", step, err)
		}

		assert.Assert(t.Name()+step, got)
	}

	update("_changed", &lambda.UpdateFunctionConfigurationInput{
		Layers: []string{"arn:aws:lambda:us-east-1:000000000000:layer:shared:2"},
		VpcConfig: &types.VpcConfig{
			SubnetIds:               []string{"subnet-2"},
			SecurityGroupIds:        []string{"sg-2"},
			Ipv6AllowedForDualStack: aws.Bool(true),
		},
		TracingConfig:    &types.TracingConfig{Mode: types.TracingModePassThrough},
		DeadLetterConfig: &types.DeadLetterConfig{TargetArn: aws.String("arn:aws:sns:us-east-1:000000000000:dead")},
		EphemeralStorage: &types.EphemeralStorage{Size: aws.Int32(2048)},
		LoggingConfig:    &types.LoggingConfig{LogFormat: types.LogFormatText, LogGroup: aws.String("/kumo/settings")},
		ImageConfig:      &types.ImageConfig{EntryPoint: []string{"/entry"}, WorkingDirectory: aws.String("/var/task")},
		KMSKeyArn:        aws.String("arn:aws:kms:us-east-1:000000000000:key/other"),
		SnapStart:        &types.SnapStart{ApplyOn: types.SnapStartApplyOnNone},
		FileSystemConfigs: []types.FileSystemConfig{{
			Arn:            aws.String("arn:aws:elasticfilesystem:us-east-1:000000000000:access-point/fsap-2"),
			LocalMountPath: aws.String("/mnt/other"),
		}},
	})
	update("_kept", &lambda.UpdateFunctionConfigurationInput{Description: aws.String("unrelated")})
	update("_removed", &lambda.UpdateFunctionConfigurationInput{
		Layers:            []string{},
		VpcConfig:         &types.VpcConfig{SubnetIds: []string{}, SecurityGroupIds: []string{}},
		DeadLetterConfig:  &types.DeadLetterConfig{TargetArn: aws.String("")},
		LoggingConfig:     &types.LoggingConfig{},
		ImageConfig:       &types.ImageConfig{},
		KMSKeyArn:         aws.String(""),
		FileSystemConfigs: []types.FileSystemConfig{},
	})
}
