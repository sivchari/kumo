//go:build integration

package integration

import (
	"context"
	"errors"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	"github.com/aws/aws-sdk-go-v2/service/lambda"
	"github.com/aws/smithy-go"
	"github.com/sivchari/golden"
)

// errorShape returns the status and error code of a failed call.
func errorShape(t *testing.T, err error) map[string]any {
	t.Helper()

	var (
		apiErr  smithy.APIError
		respErr *awshttp.ResponseError
	)

	if !errors.As(err, &apiErr) || !errors.As(err, &respErr) {
		t.Fatalf("not an API error: %v", err)
	}

	return map[string]any{"Status": respErr.HTTPStatusCode(), "Code": apiErr.ErrorCode()}
}

func TestLambda_Conflicts(t *testing.T) {
	client := newLambdaClient(t)
	functionName := uniqueName("conflict")

	createLambdaWithEndpoint(t, functionName, "http://localhost:1")

	mapping := &lambda.CreateEventSourceMappingInput{
		FunctionName:   aws.String(functionName),
		EventSourceArn: aws.String("arn:aws:sqs:us-east-1:000000000000:" + functionName),
	}

	created, err := client.CreateEventSourceMapping(t.Context(), mapping)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteEventSourceMapping(context.Background(), &lambda.DeleteEventSourceMappingInput{
			UUID: created.UUID,
		})
	})

	_, err = client.CreateEventSourceMapping(t.Context(), mapping)
	golden.New(t).Assert(t.Name()+"_mapping", errorShape(t, err))

	permission := &lambda.AddPermissionInput{
		FunctionName: aws.String(functionName),
		StatementId:  aws.String("once"),
		Action:       aws.String("lambda:InvokeFunction"),
		Principal:    aws.String("s3.amazonaws.com"),
	}
	if _, err := client.AddPermission(t.Context(), permission); err != nil {
		t.Fatal(err)
	}

	_, err = client.AddPermission(t.Context(), permission)
	golden.New(t).Assert(t.Name()+"_permission", errorShape(t, err))

	listed, err := client.ListEventSourceMappings(t.Context(), &lambda.ListEventSourceMappingsInput{
		FunctionName: aws.String("000000000000:function:" + functionName),
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(listed.EventSourceMappings) != 1 ||
		aws.ToString(listed.EventSourceMappings[0].UUID) != aws.ToString(created.UUID) {
		t.Errorf("by partial ARN: %d mappings, want the one created", len(listed.EventSourceMappings))
	}

	none, err := client.ListEventSourceMappings(t.Context(), &lambda.ListEventSourceMappingsInput{
		FunctionName: aws.String(uniqueName("no-such-function")),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_none", none)
}
