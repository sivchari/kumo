//go:build integration

package integration

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/lambda"
	"github.com/aws/aws-sdk-go-v2/service/lambda/types"
	"github.com/sivchari/golden"
)

func createMappingFunction(t *testing.T, client *lambda.Client, name string) {
	t.Helper()

	_, err := client.CreateFunction(t.Context(), &lambda.CreateFunctionInput{
		FunctionName: aws.String(name),
		Runtime:      types.RuntimePython312,
		Role:         aws.String("arn:aws:iam::000000000000:role/test-role"),
		Handler:      aws.String("index.handler"),
		Code:         &types.FunctionCode{ZipFile: []byte("fake-zip-content")},
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteFunction(context.Background(), &lambda.DeleteFunctionInput{FunctionName: aws.String(name)})
	})
}

func TestLambda_EventSourceMapping_StreamSettings(t *testing.T) {
	client := newLambdaClient(t)
	ctx := t.Context()
	functionName := "test-esm-stream-settings"
	createMappingFunction(t, client, functionName)

	assert := golden.New(t, golden.WithIgnoreFields("ResultMetadata", "UUID", "FunctionArn", "LastModified", "EventSourceMappingArn"))

	created, err := client.CreateEventSourceMapping(ctx, &lambda.CreateEventSourceMappingInput{
		FunctionName:               aws.String(functionName),
		EventSourceArn:             aws.String("arn:aws:kinesis:us-east-1:000000000000:stream/test-esm-settings"),
		StartingPosition:           types.EventSourcePositionTrimHorizon,
		BisectBatchOnFunctionError: aws.Bool(true),
		MaximumRecordAgeInSeconds:  aws.Int32(3600),
		MaximumRetryAttempts:       aws.Int32(3),
		ParallelizationFactor:      aws.Int32(2),
		TumblingWindowInSeconds:    aws.Int32(30),
		FunctionResponseTypes:      []types.FunctionResponseType{types.FunctionResponseTypeReportBatchItemFailures},
		DestinationConfig: &types.DestinationConfig{
			OnFailure: &types.OnFailure{Destination: aws.String("arn:aws:sqs:us-east-1:000000000000:test-esm-dlq")},
		},
		FilterCriteria: &types.FilterCriteria{Filters: []types.Filter{{Pattern: aws.String(`{"data":{"a":[1]}}`)}}},
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteEventSourceMapping(context.Background(), &lambda.DeleteEventSourceMappingInput{UUID: created.UUID})
	})

	assert.Assert(t.Name()+"_create", created)

	updated, err := client.UpdateEventSourceMapping(ctx, &lambda.UpdateEventSourceMappingInput{
		UUID:                 created.UUID,
		MaximumRetryAttempts: aws.Int32(0),
		FilterCriteria:       &types.FilterCriteria{},
	})
	if err != nil {
		t.Fatal(err)
	}

	assert.Assert(t.Name()+"_update", updated)
}

func TestLambda_EventSourceMapping_QueueSettings(t *testing.T) {
	client := newLambdaClient(t)
	ctx := t.Context()
	functionName := "test-esm-queue-settings"
	createMappingFunction(t, client, functionName)

	input := &lambda.CreateEventSourceMappingInput{
		FunctionName:         aws.String(functionName),
		EventSourceArn:       aws.String("arn:aws:sqs:us-east-1:000000000000:test-esm-settings"),
		MaximumRetryAttempts: aws.Int32(1),
	}

	// Only streams and Kafka have a number of retries.
	_, err := client.CreateEventSourceMapping(ctx, input)

	var invalid *types.InvalidParameterValueException
	if !errors.As(err, &invalid) {
		t.Fatalf("create with MaximumRetryAttempts: error = %v, want InvalidParameterValueException", err)
	}

	input.MaximumRetryAttempts = nil
	input.ScalingConfig = &types.ScalingConfig{MaximumConcurrency: aws.Int32(5)}
	input.MetricsConfig = &types.EventSourceMappingMetricsConfig{
		Metrics: []types.EventSourceMappingMetric{types.EventSourceMappingMetricEventCount},
	}

	created, err := client.CreateEventSourceMapping(ctx, input)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteEventSourceMapping(context.Background(), &lambda.DeleteEventSourceMappingInput{UUID: created.UUID})
	})

	golden.New(t, golden.WithIgnoreFields("ResultMetadata", "UUID", "FunctionArn", "LastModified", "EventSourceMappingArn")).
		Assert(t.Name(), created)
}

func TestLambda_EventSourceMapping_Tags(t *testing.T) {
	client := newLambdaClient(t)
	ctx := t.Context()
	functionName := "test-esm-tags"
	createMappingFunction(t, client, functionName)

	created, err := client.CreateEventSourceMapping(ctx, &lambda.CreateEventSourceMappingInput{
		FunctionName:   aws.String(functionName),
		EventSourceArn: aws.String("arn:aws:sqs:us-east-1:000000000000:test-esm-tags"),
		Tags:           map[string]string{"env": "dev"},
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteEventSourceMapping(context.Background(), &lambda.DeleteEventSourceMappingInput{UUID: created.UUID})
	})

	arn := aws.ToString(created.EventSourceMappingArn)
	if want := ":event-source-mapping:" + aws.ToString(created.UUID); !strings.HasSuffix(arn, want) {
		t.Fatalf("EventSourceMappingArn = %q, want the suffix %q", arn, want)
	}

	if _, err := client.TagResource(ctx, &lambda.TagResourceInput{
		Resource: aws.String(arn),
		Tags:     map[string]string{"team": "a"},
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := client.UntagResource(ctx, &lambda.UntagResourceInput{
		Resource: aws.String(arn),
		TagKeys:  []string{"env"},
	}); err != nil {
		t.Fatal(err)
	}

	tags, err := client.ListTags(ctx, &lambda.ListTagsInput{Resource: aws.String(arn)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name(), tags)
}
