//go:build integration

package integration

import (
	"context"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/lambda"
	"github.com/aws/aws-sdk-go-v2/service/lambda/types"
)

// CreateFunction takes a name or an ARN as FunctionName and refuses what is not
// a function name.
func TestLambda_CreateFunctionName(t *testing.T) {
	client := newLambdaClient(t)
	ctx := t.Context()

	create := func(functionName string) (*lambda.CreateFunctionOutput, error) {
		out, err := client.CreateFunction(ctx, &lambda.CreateFunctionInput{
			FunctionName: aws.String(functionName),
			Runtime:      types.RuntimeProvidedal2,
			Role:         aws.String(lambdaRoleARN),
			Handler:      aws.String("bootstrap"),
			Code:         &types.FunctionCode{ZipFile: []byte("fake")},
		})
		if err == nil {
			t.Cleanup(func() {
				_, _ = client.DeleteFunction(context.Background(), &lambda.DeleteFunctionInput{FunctionName: out.FunctionName})
			})
		}

		return out, err
	}

	for _, refused := range []string{
		"has space",
		"has/slash",
		"test-name-" + strings.Repeat("a", 55),
		"test-name-qualified:live",
	} {
		_, err := create(refused)
		assertAPIErrorCode(t, err, "InvalidParameterValueException")
	}

	longest := "test-name-" + strings.Repeat("b", 54)
	if _, err := create(longest); err != nil {
		t.Errorf("a name of 64 characters: %v", err)
	}

	out, err := create("arn:aws:lambda:us-east-1:000000000000:function:test-name-from-arn")
	if err != nil {
		t.Fatal(err)
	}

	if got := aws.ToString(out.FunctionName); got != "test-name-from-arn" {
		t.Errorf("FunctionName = %q, want the name in the ARN", got)
	}

	if got := aws.ToString(out.FunctionArn); got != "arn:aws:lambda:us-east-1:000000000000:function:test-name-from-arn" {
		t.Errorf("FunctionArn = %q, want the ARN given", got)
	}
}

// The list operations refuse a MaxItems outside the documented range.
func TestLambda_MaxItemsRange(t *testing.T) {
	client := newLambdaClient(t)
	ctx := t.Context()
	name := aws.String("test-max-items")

	createPagingFunctions(t, client, *name)

	lists := map[string]func(maxItems int32) error{
		"ListFunctions": func(maxItems int32) error {
			_, err := client.ListFunctions(ctx, &lambda.ListFunctionsInput{MaxItems: aws.Int32(maxItems)})

			return err
		},
		"ListEventSourceMappings": func(maxItems int32) error {
			_, err := client.ListEventSourceMappings(ctx, &lambda.ListEventSourceMappingsInput{MaxItems: aws.Int32(maxItems)})

			return err
		},
		"ListVersionsByFunction": func(maxItems int32) error {
			_, err := client.ListVersionsByFunction(ctx, &lambda.ListVersionsByFunctionInput{
				FunctionName: name, MaxItems: aws.Int32(maxItems),
			})

			return err
		},
		"ListAliases": func(maxItems int32) error {
			_, err := client.ListAliases(ctx, &lambda.ListAliasesInput{FunctionName: name, MaxItems: aws.Int32(maxItems)})

			return err
		},
	}

	for operation, list := range lists {
		t.Run(operation, func(t *testing.T) {
			for _, maxItems := range []int32{0, 10001} {
				assertAPIErrorCode(t, list(maxItems), "InvalidParameterValueException")
			}

			if err := list(10000); err != nil {
				t.Errorf("MaxItems 10000: %v", err)
			}
		})
	}
}
