//go:build integration

package integration

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/lambda"
	"github.com/sivchari/golden"
)

// A function created again under the name of a deleted one does not inherit
// the Runtime API handler that polled for the old one.
func TestLambda_DeleteForgetsRuntimeHandler(t *testing.T) {
	client := newLambdaClient(t)
	functionName := uniqueName("deleted-runtime")

	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"from":"endpoint"}`))
	}))
	t.Cleanup(endpoint.Close)

	// A handler polls once and goes away.
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		testEndpoint()+"/_runtime/"+functionName+"/2018-06-01/runtime/invocation/next", http.NoBody)
	if err != nil {
		t.Fatal(err)
	}

	if resp, err := http.DefaultClient.Do(req); err == nil {
		_ = resp.Body.Close()
		t.Fatalf("poll answered %d without an invocation", resp.StatusCode)
	}

	createLambdaWithEndpoint(t, functionName, endpoint.URL)

	if _, err := client.DeleteFunction(t.Context(), &lambda.DeleteFunctionInput{
		FunctionName: aws.String(functionName),
	}); err != nil {
		t.Fatal(err)
	}

	createLambdaWithEndpoint(t, functionName, endpoint.URL)

	invokeCtx, cancelInvoke := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancelInvoke()

	out, err := client.Invoke(invokeCtx, &lambda.InvokeInput{FunctionName: aws.String(functionName)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name(), map[string]any{
		"StatusCode": out.StatusCode,
		"Payload":    string(out.Payload),
	})
}
