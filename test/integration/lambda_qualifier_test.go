//go:build integration

package integration

import (
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/lambda"
	"github.com/sivchari/golden"
)

func TestLambda_Qualifier(t *testing.T) {
	client := newLambdaClient(t)
	functionName := aws.String(uniqueName("qualifier"))

	createLambdaWithEndpoint(t, *functionName, "http://localhost:1")

	_, err := client.GetFunction(t.Context(), &lambda.GetFunctionInput{
		FunctionName: functionName, Qualifier: aws.String("live"),
	})
	assertAPIErrorCode(t, err, "ResourceNotFoundException")

	_, err = client.Invoke(t.Context(), &lambda.InvokeInput{
		FunctionName: functionName, Qualifier: aws.String("1"),
	})
	assertAPIErrorCode(t, err, "ResourceNotFoundException")

	_, err = client.DeleteFunction(t.Context(), &lambda.DeleteFunctionInput{
		FunctionName: functionName, Qualifier: aws.String("$LATEST"),
	})
	golden.New(t).Assert(t.Name()+"_delete_latest", apiErrorOf(t, err))

	_, err = client.AddPermission(t.Context(), &lambda.AddPermissionInput{
		FunctionName: functionName, Qualifier: aws.String("$LATEST"),
		StatementId: aws.String("s"), Action: aws.String("lambda:InvokeFunction"),
		Principal: aws.String("s3.amazonaws.com"),
	})
	golden.New(t).Assert(t.Name()+"_permission_latest", apiErrorOf(t, err))

	// Deleting a version that does not exist succeeds and leaves the function.
	if _, err := client.DeleteFunction(t.Context(), &lambda.DeleteFunctionInput{
		FunctionName: functionName, Qualifier: aws.String("1"),
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := client.GetFunction(t.Context(), &lambda.GetFunctionInput{
		FunctionName: functionName, Qualifier: aws.String("$LATEST"),
	}); err != nil {
		t.Errorf("GetFunction $LATEST: %v", err)
	}
}
