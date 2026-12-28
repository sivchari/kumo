//go:build integration

package integration

import (
	"encoding/base64"
	"regexp"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/aws/middleware"
	"github.com/aws/aws-sdk-go-v2/service/lambda"
	"github.com/aws/aws-sdk-go-v2/service/lambda/types"
)

// LogType Tail returns the lines Lambda itself logs about the invocation.
func TestLambdaRuntime_LogTail(t *testing.T) {
	client := newLambdaClient(t)
	functionName := "runtime-log-tail-fn"

	startRuntimeFunction(t, client, functionName, 120)
	invokeUntilServed(t, client, functionName)

	invoke := func(logType types.LogType) (*lambda.InvokeOutput, error) {
		return client.Invoke(t.Context(), &lambda.InvokeInput{
			FunctionName: aws.String(functionName),
			LogType:      logType,
		})
	}

	out, err := invoke(types.LogTypeTail)
	if err != nil {
		t.Fatal(err)
	}

	tail, err := base64.StdEncoding.DecodeString(aws.ToString(out.LogResult))
	if err != nil {
		t.Fatalf("LogResult is not base64: %v", err)
	}

	requestID, _ := middleware.GetRequestIDMetadata(out.ResultMetadata)
	want := regexp.MustCompile(`^START RequestId: ` + requestID + ` Version: \$LATEST\n` +
		`END RequestId: ` + requestID + `\n` +
		`REPORT RequestId: ` + requestID + `\tDuration: \d+\.\d\d ms\tBilled Duration: \d+ ms\tMemory Size: 128 MB\t\n$`)

	if !want.Match(tail) {
		t.Errorf("log tail = %q, want it to match %s", tail, want)
	}

	without, err := invoke(types.LogTypeNone)
	if err != nil {
		t.Fatal(err)
	}

	if without.LogResult != nil {
		t.Errorf("LogResult of LogType None = %q, want none", *without.LogResult)
	}

	_, err = invoke(types.LogType("All"))
	assertAPIErrorCode(t, err, "InvalidParameterValueException")
}
