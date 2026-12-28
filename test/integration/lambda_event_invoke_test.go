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

// Each version and alias has its own settings for asynchronous invocations:
// Put replaces them, Update changes what it names, and they go with what they
// belong to.
func TestLambda_EventInvokeConfig(t *testing.T) {
	client := newLambdaClient(t)
	ctx := t.Context()
	name := aws.String("test-event-invoke-config")
	queue := aws.String("arn:aws:sqs:us-east-1:000000000000:failed")
	topic := aws.String("arn:aws:sns:us-east-1:000000000000:done")
	assert := golden.New(t, golden.WithIgnoreFields("ResultMetadata", "LastModified"))

	if _, err := client.CreateFunction(ctx, &lambda.CreateFunctionInput{
		FunctionName: name,
		Runtime:      types.RuntimeProvidedal2,
		Role:         aws.String(lambdaRoleARN),
		Handler:      aws.String("bootstrap"),
		Code:         &types.FunctionCode{ZipFile: []byte("fake")},
	}); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteFunction(context.Background(), &lambda.DeleteFunctionInput{FunctionName: name})
	})

	createLambdaAlias(t, client, &lambda.CreateAliasInput{
		FunctionName: name, Name: aws.String(lambdaAliasName),
		FunctionVersion: aws.String(publishLambdaVersion(t, client, *name)),
	})

	put := func(step string, input *lambda.PutFunctionEventInvokeConfigInput) {
		input.FunctionName = name

		out, err := client.PutFunctionEventInvokeConfig(ctx, input)
		if err != nil {
			t.Fatalf("%s: %v", step, err)
		}

		if out.LastModified == nil || out.LastModified.IsZero() {
			t.Errorf("%s: LastModified is not set", step)
		}

		assert.Assert(t.Name()+"_"+step, out)
	}

	get := func(step, qualifier string) {
		input := &lambda.GetFunctionEventInvokeConfigInput{FunctionName: name}
		if qualifier != "" {
			input.Qualifier = aws.String(qualifier)
		}

		out, err := client.GetFunctionEventInvokeConfig(ctx, input)
		if err != nil {
			t.Fatalf("%s: %v", step, err)
		}

		assert.Assert(t.Name()+"_"+step, out)
	}

	put("put", &lambda.PutFunctionEventInvokeConfigInput{
		MaximumRetryAttempts:     aws.Int32(0),
		MaximumEventAgeInSeconds: aws.Int32(60),
		DestinationConfig: &types.DestinationConfig{
			OnFailure: &types.OnFailure{Destination: queue},
		},
	})
	put("put_alias", &lambda.PutFunctionEventInvokeConfigInput{
		Qualifier:            aws.String(lambdaAliasName),
		MaximumRetryAttempts: aws.Int32(1),
	})

	if _, err := client.UpdateFunctionEventInvokeConfig(ctx, &lambda.UpdateFunctionEventInvokeConfigInput{
		FunctionName:      name,
		DestinationConfig: &types.DestinationConfig{OnSuccess: &types.OnSuccess{Destination: topic}},
	}); err != nil {
		t.Fatal(err)
	}

	get("updated", "")
	get("alias", lambdaAliasName)

	list, err := client.ListFunctionEventInvokeConfigs(ctx, &lambda.ListFunctionEventInvokeConfigsInput{
		FunctionName: name, MaxItems: aws.Int32(1),
	})
	if err != nil {
		t.Fatal(err)
	}

	assert.Assert(t.Name()+"_list_first", list)

	rest, err := client.ListFunctionEventInvokeConfigs(ctx, &lambda.ListFunctionEventInvokeConfigsInput{
		FunctionName: name, Marker: list.NextMarker,
	})
	if err != nil {
		t.Fatal(err)
	}

	assert.Assert(t.Name()+"_list_rest", rest)

	put("put_again", &lambda.PutFunctionEventInvokeConfigInput{MaximumRetryAttempts: aws.Int32(2)})

	if _, err := client.DeleteFunctionEventInvokeConfig(ctx, &lambda.DeleteFunctionEventInvokeConfigInput{
		FunctionName: name,
	}); err != nil {
		t.Fatal(err)
	}

	_, err = client.GetFunctionEventInvokeConfig(ctx, &lambda.GetFunctionEventInvokeConfigInput{FunctionName: name})
	assertAPIErrorCode(t, err, "ResourceNotFoundException")

	_, err = client.UpdateFunctionEventInvokeConfig(ctx, &lambda.UpdateFunctionEventInvokeConfigInput{
		FunctionName: name, MaximumRetryAttempts: aws.Int32(1),
	})
	assertAPIErrorCode(t, err, "ResourceNotFoundException")

	_, err = client.DeleteFunctionEventInvokeConfig(ctx, &lambda.DeleteFunctionEventInvokeConfigInput{FunctionName: name})
	assertAPIErrorCode(t, err, "ResourceNotFoundException")

	_, err = client.PutFunctionEventInvokeConfig(ctx, &lambda.PutFunctionEventInvokeConfigInput{
		FunctionName: name, Qualifier: aws.String("missing"),
	})
	assertAPIErrorCode(t, err, "ResourceNotFoundException")

	for _, refused := range []*lambda.PutFunctionEventInvokeConfigInput{
		{MaximumRetryAttempts: aws.Int32(3)},
		{MaximumEventAgeInSeconds: aws.Int32(59)},
		{MaximumEventAgeInSeconds: aws.Int32(21601)},
		{DestinationConfig: &types.DestinationConfig{
			OnSuccess: &types.OnSuccess{Destination: aws.String("arn:aws:s3:::results")},
		}},
		{DestinationConfig: &types.DestinationConfig{
			OnFailure: &types.OnFailure{Destination: aws.String("arn:aws:sqs:us-east-1:000000000000:failed.fifo")},
		}},
	} {
		refused.FunctionName = name

		_, err := client.PutFunctionEventInvokeConfig(ctx, refused)
		assertAPIErrorCode(t, err, "InvalidParameterValueException")
	}

	// An alias takes its settings with it.
	if _, err := client.DeleteAlias(ctx, &lambda.DeleteAliasInput{
		FunctionName: name, Name: aws.String(lambdaAliasName),
	}); err != nil {
		t.Fatal(err)
	}

	left, err := client.ListFunctionEventInvokeConfigs(ctx, &lambda.ListFunctionEventInvokeConfigsInput{FunctionName: name})
	if err != nil {
		t.Fatal(err)
	}

	if len(left.FunctionEventInvokeConfigs) != 0 {
		t.Errorf("settings left after the alias was deleted: %+v", left.FunctionEventInvokeConfigs)
	}
}
