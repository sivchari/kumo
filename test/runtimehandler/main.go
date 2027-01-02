// Command runtimehandler is a real AWS Lambda handler (lambda.Start) used by
// the integration tests to verify that an unmodified lambda.Start binary runs
// against kumo's Runtime API via AWS_LAMBDA_RUNTIME_API, with no external RIE.
package main

import (
	"context"
	"os"
	"time"

	"github.com/aws/aws-lambda-go/lambda"
	"github.com/aws/aws-lambda-go/lambdacontext"
)

func handler(ctx context.Context, event map[string]any) (map[string]any, error) {
	// A delivery stream that transforms records gets them back as they are.
	if records, ok := event["records"].([]any); ok && event["deliveryStreamArn"] != nil {
		for _, record := range records {
			if fields, ok := record.(map[string]any); ok {
				fields["result"] = "Ok"
			}
		}

		return map[string]any{"records": records}, nil
	}

	resp := map[string]any{
		"handled": true,
		"echo":    event,
	}

	if lc, ok := lambdacontext.FromContext(ctx); ok {
		resp["requestId"] = lc.AwsRequestID
		resp["invokedFunctionArn"] = lc.InvokedFunctionArn
	}

	// lambda.Start sets this from Lambda-Runtime-Trace-Id.
	resp["traceId"] = os.Getenv("_X_AMZN_TRACE_ID")

	// lambda.Start derives ctx's deadline from Lambda-Runtime-Deadline-Ms.
	if deadline, ok := ctx.Deadline(); ok {
		resp["remainingMs"] = time.Until(deadline).Milliseconds()
	}

	return resp, nil
}

func main() {
	lambda.Start(handler)
}
