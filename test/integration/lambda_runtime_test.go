//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/aws/middleware"
	"github.com/aws/aws-sdk-go-v2/service/lambda"
	"github.com/aws/aws-sdk-go-v2/service/lambda/types"
)

// lambdaRuntimeAPIHost is the host:port a handler uses to reach kumo's
// Runtime API (AWS_LAMBDA_RUNTIME_API=<host>/_runtime/{functionName}).
var lambdaRuntimeAPIHost = strings.TrimPrefix(testEndpoint(), "http://")

// startRuntimeFunction creates functionName in kumo with the given Timeout
// (seconds; 0 leaves Lambda's default) and no InvokeEndpoint, then starts the
// real lambda.Start handler (test/runtimehandler) pointed at kumo's Runtime
// API to serve it.
func startRuntimeFunction(t *testing.T, client *lambda.Client, functionName string, timeoutSeconds int32) {
	t.Helper()

	ctx := t.Context()

	// Build the real lambda.Start handler (test module root is the parent dir).
	bin := filepath.Join(t.TempDir(), "runtimehandler")

	build := exec.CommandContext(ctx, "go", "build", "-o", bin, "./runtimehandler")
	build.Dir = ".."

	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build handler: %v\n%s", err, out)
	}

	input := &lambda.CreateFunctionInput{
		FunctionName: aws.String(functionName),
		Runtime:      types.RuntimeProvidedal2,
		Role:         aws.String("arn:aws:iam::000000000000:role/test-role"),
		Handler:      aws.String("bootstrap"),
		Code:         &types.FunctionCode{ZipFile: []byte("fake")},
	}
	if timeoutSeconds > 0 {
		input.Timeout = aws.Int32(timeoutSeconds)
	}

	if _, err := client.CreateFunction(ctx, input); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteFunction(context.Background(), &lambda.DeleteFunctionInput{
			FunctionName: aws.String(functionName),
		})
	})

	// lambda.Start polls .../_runtime/{functionName}/2018-06-01/runtime/invocation/next.
	handler := exec.CommandContext(ctx, bin)
	handler.Env = append(os.Environ(),
		"AWS_LAMBDA_RUNTIME_API="+lambdaRuntimeAPIHost+"/_runtime/"+functionName,
	)

	if err := handler.Start(); err != nil {
		t.Fatalf("start handler: %v", err)
	}

	t.Cleanup(func() { _ = handler.Process.Kill() })
}

// invokeUntilServed invokes functionName until the Runtime API handler is
// serving it (the handler registers by polling next) and returns the payload.
func invokeUntilServed(t *testing.T, client *lambda.Client, functionName string) string {
	t.Helper()

	deadline := time.Now().Add(15 * time.Second)

	for {
		out, err := client.Invoke(t.Context(), &lambda.InvokeInput{
			FunctionName: aws.String(functionName),
			Payload:      []byte(`{"key":"value"}`),
		})
		if err == nil && out.FunctionError == nil {
			return string(out.Payload)
		}

		if time.Now().After(deadline) {
			t.Fatalf("invoke never succeeded via runtime handler: err=%v", err)
		}

		time.Sleep(200 * time.Millisecond)
	}
}

// TestLambdaRuntime_Invoke proves that an unmodified lambda.Start binary runs
// against kumo via the Runtime API: it gets the event, the request ID the
// caller reads, a deadline from the function's Timeout, the trace of a
// function URL request and the ARN of the alias whose URL was called.
func TestLambdaRuntime_Invoke(t *testing.T) {
	client := newLambdaClient(t)
	functionName := "runtime-api-fn"

	startRuntimeFunction(t, client, functionName, 120)
	invokeUntilServed(t, client, functionName)

	out, err := client.Invoke(t.Context(), &lambda.InvokeInput{
		FunctionName: aws.String(functionName),
		Payload:      []byte(`{"key":"value"}`),
	})
	if err != nil {
		t.Fatal(err)
	}

	var resp struct {
		Echo        map[string]string `json:"echo"`
		RequestID   string            `json:"requestId"`
		RemainingMs int64             `json:"remainingMs"`
	}
	if err := json.Unmarshal(out.Payload, &resp); err != nil {
		t.Fatalf("decode handler response %s: %v", out.Payload, err)
	}

	if resp.Echo["key"] != "value" {
		t.Errorf("handler did not receive the event payload: %s", out.Payload)
	}

	got, ok := middleware.GetRequestIDMetadata(out.ResultMetadata)
	if !ok || got == "" || got != resp.RequestID {
		t.Errorf("request ID of the response = %q, want that of the function, %q", got, resp.RequestID)
	}

	remaining := time.Duration(resp.RemainingMs) * time.Millisecond
	if remaining < 110*time.Second || remaining > 120*time.Second {
		t.Errorf("handler saw %v remaining, want ~120s (the function's Timeout)", remaining)
	}

	urlID := addFunctionURL(t, functionName, types.FunctionUrlAuthTypeNone, nil)

	const trace = "Root=1-5759e988-bd862e3fe1be46a994272793;Sampled=1"

	req := newFunctionURLRequest(t, http.MethodGet, urlID, "/", http.NoBody)
	req.Header.Set("X-Amzn-Trace-Id", trace)

	urlResp, body := callFunctionURL(t, req)
	if urlResp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"traceId":"`+trace+`"`) {
		t.Errorf("status %d, body %s: want the trace %q", urlResp.StatusCode, body, trace)
	}

	// Version numbers go on where an earlier run of this function left them.
	version := publishLambdaVersion(t, client, functionName)
	createLambdaAlias(t, client, &lambda.CreateAliasInput{
		FunctionName: aws.String(functionName), Name: aws.String(lambdaAliasName), FunctionVersion: aws.String(version),
	})

	aliasURL, err := client.CreateFunctionUrlConfig(t.Context(), &lambda.CreateFunctionUrlConfigInput{
		FunctionName: aws.String(functionName),
		Qualifier:    aws.String(lambdaAliasName),
		AuthType:     types.FunctionUrlAuthTypeNone,
	})
	if err != nil {
		t.Fatalf("CreateFunctionUrlConfig: %v", err)
	}

	aliasURLID, _, _ := strings.Cut(strings.TrimPrefix(aws.ToString(aliasURL.FunctionUrl), "https://"), ".")

	fn, err := client.GetFunctionConfiguration(t.Context(), &lambda.GetFunctionConfigurationInput{
		FunctionName: aws.String(functionName),
	})
	if err != nil {
		t.Fatal(err)
	}

	urlResp, body = callFunctionURL(t, newFunctionURLRequest(t, http.MethodGet, aliasURLID, "/", http.NoBody))
	// The whole ARN, so that the region is the function's.
	want := `"invokedFunctionArn":"` + aws.ToString(fn.FunctionArn) + ":" + lambdaAliasName + `"`

	if urlResp.StatusCode != http.StatusOK || !strings.Contains(string(body), want) {
		t.Errorf("status %d, body %s: want the handler invoked as the alias", urlResp.StatusCode, body)
	}
}
