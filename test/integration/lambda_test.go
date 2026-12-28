//go:build integration

package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/lambda"
	"github.com/aws/aws-sdk-go-v2/service/lambda/types"
	"github.com/sivchari/golden"
)

// lambdaScopeAuthorization is the Authorization header raw HTTP tests attach
// so kumo routes the request to the Lambda scope router. It mirrors
// internal/awsauth.ScopeHeader("lambda"); this module cannot import it
// without pulling kumo's dependency graph into test/go.mod.
const lambdaScopeAuthorization = "AWS4-HMAC-SHA256 Credential=kumo/19700101/us-east-1/lambda/aws4_request, SignedHeaders=host, Signature=internal"

func newLambdaClient(t *testing.T) *lambda.Client {
	t.Helper()

	return lambda.NewFromConfig(awsConfig(t), func(o *lambda.Options) {
		o.BaseEndpoint = aws.String(testEndpoint())
	})
}

func TestLambda_CreateAndDeleteFunction(t *testing.T) {
	client := newLambdaClient(t)
	ctx := t.Context()
	functionName := "test-function-create-delete"

	// Create function.
	createOutput, err := client.CreateFunction(ctx, &lambda.CreateFunctionInput{
		FunctionName: aws.String(functionName),
		Runtime:      types.RuntimePython312,
		Role:         aws.String("arn:aws:iam::000000000000:role/test-role"),
		Handler:      aws.String("index.handler"),
		Code: &types.FunctionCode{
			ZipFile: []byte("fake-zip-content"),
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata", "FunctionArn", "CodeSha256", "LastModified", "RevisionId")).Assert(t.Name()+"_create", createOutput)

	// Delete function.
	_, err = client.DeleteFunction(context.Background(), &lambda.DeleteFunctionInput{
		FunctionName: aws.String(functionName),
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestLambda_GetFunction(t *testing.T) {
	client := newLambdaClient(t)
	ctx := t.Context()
	functionName := "test-function-get"

	// Create function.
	_, err := client.CreateFunction(ctx, &lambda.CreateFunctionInput{
		FunctionName: aws.String(functionName),
		Runtime:      types.RuntimePython312,
		Role:         aws.String("arn:aws:iam::000000000000:role/test-role"),
		Handler:      aws.String("index.handler"),
		Code: &types.FunctionCode{
			ZipFile: []byte("fake-zip-content"),
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteFunction(context.Background(), &lambda.DeleteFunctionInput{
			FunctionName: aws.String(functionName),
		})
	})

	// Get function.
	getOutput, err := client.GetFunction(ctx, &lambda.GetFunctionInput{
		FunctionName: aws.String(functionName),
	})
	if err != nil {
		t.Fatal(err)
	}

	// Location is built from the address kumo listens on, so it varies with
	// the port the server runs on; assert it against the test endpoint instead.
	if getOutput.Code == nil {
		t.Fatal("Code is nil")
	}

	location, err := url.Parse(aws.ToString(getOutput.Code.Location))
	if err != nil {
		t.Fatal(err)
	}

	endpoint, err := url.Parse(testEndpoint())
	if err != nil {
		t.Fatal(err)
	}

	if location.Port() != endpoint.Port() || location.Path != "/lambda-code/"+functionName {
		t.Errorf("Code.Location = %q, want port %q and path %q", location, endpoint.Port(), "/lambda-code/"+functionName)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata", "FunctionArn", "CodeSha256", "LastModified", "Location", "RevisionId")).Assert(t.Name()+"_get", getOutput)
}

// createPagingFunctions creates one function per name and deletes them when
// the test ends.
func createPagingFunctions(t *testing.T, client *lambda.Client, names ...string) {
	t.Helper()

	for _, name := range names {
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
			_, _ = client.DeleteFunction(context.Background(), &lambda.DeleteFunctionInput{
				FunctionName: aws.String(name),
			})
		})
	}
}

// createPagingMappings maps count queues to the function and deletes the
// mappings when the test ends.
func createPagingMappings(t *testing.T, client *lambda.Client, functionName string, count int) []string {
	t.Helper()

	uuids := make([]string, 0, count)

	for i := range count {
		out, err := client.CreateEventSourceMapping(t.Context(), &lambda.CreateEventSourceMappingInput{
			FunctionName:   aws.String(functionName),
			EventSourceArn: aws.String(fmt.Sprintf("arn:aws:sqs:us-east-1:000000000000:%s-%03d", functionName, i)),
		})
		if err != nil {
			t.Fatal(err)
		}

		uuids = append(uuids, aws.ToString(out.UUID))

		t.Cleanup(func() {
			_, _ = client.DeleteEventSourceMapping(context.Background(), &lambda.DeleteEventSourceMappingInput{
				UUID: out.UUID,
			})
		})
	}

	return uuids
}

// pagedFunctionNames reads every page of ListFunctions and returns the names
// with the prefix in the order the pages gave them.
func pagedFunctionNames(t *testing.T, client *lambda.Client, prefix string, maxItems int32) []string {
	t.Helper()

	var names []string

	input := &lambda.ListFunctionsInput{MaxItems: aws.Int32(maxItems)}

	for range 500 {
		out, err := client.ListFunctions(t.Context(), input)
		if err != nil {
			t.Fatal(err)
		}

		for _, fn := range out.Functions {
			if name := aws.ToString(fn.FunctionName); strings.HasPrefix(name, prefix) {
				names = append(names, name)
			}
		}

		if out.NextMarker == nil {
			return names
		}

		input.Marker = out.NextMarker
	}

	t.Fatal("ListFunctions did not finish paging")

	return nil
}

// pagedMappingUUIDs reads every page of the function's event source mappings.
func pagedMappingUUIDs(t *testing.T, client *lambda.Client, functionName string, maxItems int32) []string {
	t.Helper()

	var uuids []string

	input := &lambda.ListEventSourceMappingsInput{
		FunctionName: aws.String(functionName),
		MaxItems:     aws.Int32(maxItems),
	}

	for range 500 {
		out, err := client.ListEventSourceMappings(t.Context(), input)
		if err != nil {
			t.Fatal(err)
		}

		for _, mapping := range out.EventSourceMappings {
			uuids = append(uuids, aws.ToString(mapping.UUID))
		}

		if out.NextMarker == nil {
			return uuids
		}

		input.Marker = out.NextMarker
	}

	t.Fatal("ListEventSourceMappings did not finish paging")

	return nil
}

func TestLambda_ListFunctionsPaging(t *testing.T) {
	client := newLambdaClient(t)
	createPagingFunctions(t, client,
		"test-paging-fn-d", "test-paging-fn-a", "test-paging-fn-e", "test-paging-fn-c", "test-paging-fn-b")

	all := pagedFunctionNames(t, client, "test-paging-fn-", 2)

	// The marker of a page that ended with b still resumes after b once b is gone.
	_, err := client.DeleteFunction(t.Context(), &lambda.DeleteFunctionInput{
		FunctionName: aws.String("test-paging-fn-b"),
	})
	if err != nil {
		t.Fatal(err)
	}

	next, err := client.ListFunctions(t.Context(), &lambda.ListFunctionsInput{
		Marker:   aws.String("test-paging-fn-b"),
		MaxItems: aws.Int32(2),
	})
	if err != nil {
		t.Fatal(err)
	}

	afterDeleted := make([]string, 0, len(next.Functions))
	for _, fn := range next.Functions {
		afterDeleted = append(afterDeleted, aws.ToString(fn.FunctionName))
	}

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), map[string]any{
		"allPages":           all,
		"afterDeletedMarker": afterDeleted,
		"pagedAfterDeletion": pagedFunctionNames(t, client, "test-paging-fn-", 2),
	})
}

func TestLambda_ListEventSourceMappingsPaging(t *testing.T) {
	client := newLambdaClient(t)
	createPagingFunctions(t, client, "test-paging-mapping-fn")

	created := createPagingMappings(t, client, "test-paging-mapping-fn", 7)
	slices.Sort(created)

	all := pagedMappingUUIDs(t, client, "test-paging-mapping-fn", 2)

	_, err := client.DeleteEventSourceMapping(t.Context(), &lambda.DeleteEventSourceMappingInput{
		UUID: aws.String(created[1]),
	})
	if err != nil {
		t.Fatal(err)
	}

	next, err := client.ListEventSourceMappings(t.Context(), &lambda.ListEventSourceMappingsInput{
		FunctionName: aws.String("test-paging-mapping-fn"),
		Marker:       aws.String(created[1]),
		MaxItems:     aws.Int32(1),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name(), map[string]any{
		"allPagesInUUIDOrder": slices.Equal(all, created),
		"resumesAfterDeletedMarker": len(next.EventSourceMappings) == 1 &&
			aws.ToString(next.EventSourceMappings[0].UUID) == created[2],
	})
}

// A response holds at most 50 functions and 100 event source mappings, whatever
// MaxItems asks for.
func TestLambda_ListPageCaps(t *testing.T) {
	client := newLambdaClient(t)

	names := make([]string, 0, 51)
	for i := range 51 {
		names = append(names, fmt.Sprintf("test-page-cap-fn-%02d", i))
	}

	createPagingFunctions(t, client, names...)
	createPagingMappings(t, client, names[0], 101)

	functions, err := client.ListFunctions(t.Context(), &lambda.ListFunctionsInput{MaxItems: aws.Int32(10000)})
	if err != nil {
		t.Fatal(err)
	}

	mappings, err := client.ListEventSourceMappings(t.Context(), &lambda.ListEventSourceMappingsInput{
		FunctionName: aws.String(names[0]),
		MaxItems:     aws.Int32(10000),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name(), map[string]any{
		"functionsInFirstPage": len(functions.Functions),
		"functionsHaveMore":    functions.NextMarker != nil,
		"mappingsInFirstPage":  len(mappings.EventSourceMappings),
		"mappingsInAllPages":   len(pagedMappingUUIDs(t, client, names[0], 10000)),
	})
}

func TestLambda_PageSize(t *testing.T) {
	client := newLambdaClient(t)
	ctx := t.Context()

	_, functionsErr := client.ListFunctions(ctx, &lambda.ListFunctionsInput{MaxItems: aws.Int32(-1)})
	_, mappingsErr := client.ListEventSourceMappings(ctx, &lambda.ListEventSourceMappingsInput{MaxItems: aws.Int32(-1)})

	golden.New(t).Assert(t.Name(), map[string]any{
		"negativeListFunctions":           pageSizeRefusalOf(t, functionsErr),
		"negativeListEventSourceMappings": pageSizeRefusalOf(t, mappingsErr),
	})
}

func TestLambda_ListFunctions(t *testing.T) {
	client := newLambdaClient(t)
	ctx := t.Context()
	functionName := "test-function-list"

	// Create function.
	createOutput, err := client.CreateFunction(ctx, &lambda.CreateFunctionInput{
		FunctionName: aws.String(functionName),
		Runtime:      types.RuntimePython312,
		Role:         aws.String("arn:aws:iam::000000000000:role/test-role"),
		Handler:      aws.String("index.handler"),
		Code: &types.FunctionCode{
			ZipFile: []byte("fake-zip-content"),
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteFunction(context.Background(), &lambda.DeleteFunctionInput{
			FunctionName: aws.String(functionName),
		})
	})

	// List functions.
	listOutput, err := client.ListFunctions(ctx, &lambda.ListFunctionsInput{})
	if err != nil {
		t.Fatal(err)
	}

	found := false

	for _, fn := range listOutput.Functions {
		if fn.FunctionArn != nil && *fn.FunctionArn == *createOutput.FunctionArn {
			found = true

			break
		}
	}

	if !found {
		t.Errorf("function %s not found in list", *createOutput.FunctionArn)
	}
}

func TestLambda_Invoke(t *testing.T) {
	client := newLambdaClient(t)
	ctx := t.Context()
	functionName := "test-function-invoke-no-backend"

	// Create a function with no InvokeEndpoint and no Runtime API handler.
	_, err := client.CreateFunction(ctx, &lambda.CreateFunctionInput{
		FunctionName: aws.String(functionName),
		Runtime:      types.RuntimePython312,
		Role:         aws.String("arn:aws:iam::000000000000:role/test-role"),
		Handler:      aws.String("index.handler"),
		Code: &types.FunctionCode{
			ZipFile: []byte("fake-zip-content"),
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteFunction(context.Background(), &lambda.DeleteFunctionInput{
			FunctionName: aws.String(functionName),
		})
	})

	// A RequestResponse invoke of a function with nothing to execute fails:
	// kumo does not run code and no longer fabricates an echo response. To
	// actually invoke, set InvokeEndpoint or run a handler against the
	// Runtime API (see TestLambda_InvokeWithEndpoint / the runtime tests).
	_, err = client.Invoke(ctx, &lambda.InvokeInput{
		FunctionName: aws.String(functionName),
		Payload:      []byte(`{"key": "value"}`),
	})
	if err == nil {
		t.Fatal("expected error invoking a function with no runtime handler or InvokeEndpoint")
	}
}

func TestLambda_InvokeWithEndpoint(t *testing.T) {
	// Start mock Lambda endpoint server.
	mockServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		// Echo back the payload with a wrapper.
		response := map[string]any{
			"statusCode": 200,
			"body":       string(body),
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(response)
	}))
	t.Cleanup(mockServer.Close)

	ctx := t.Context()
	functionName := "test-function-invoke-endpoint"

	// Create function with InvokeEndpoint using raw HTTP request.
	createReq := map[string]any{
		"FunctionName":   functionName,
		"Runtime":        "python3.12",
		"Role":           "arn:aws:iam::000000000000:role/test-role",
		"Handler":        "index.handler",
		"InvokeEndpoint": mockServer.URL,
		"Code": map[string]any{
			"ZipFile": []byte("fake-zip-content"),
		},
	}
	createBody, _ := json.Marshal(createReq)

	req, _ := http.NewRequestWithContext(ctx, http.MethodPost,
		testEndpoint()+"/2015-03-31/functions", bytes.NewReader(createBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", lambdaScopeAuthorization)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("failed to create function: %v", err)
	}
	resp.Body.Close()

	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("unexpected status code: %d", resp.StatusCode)
	}

	t.Cleanup(func() {
		delReq, _ := http.NewRequestWithContext(context.Background(), http.MethodDelete,
			testEndpoint()+"/2015-03-31/functions/"+functionName, nil)
		delReq.Header.Set("Authorization", lambdaScopeAuthorization)
		delResp, _ := http.DefaultClient.Do(delReq)
		if delResp != nil {
			delResp.Body.Close()
		}
	})

	// Invoke function.
	payload := []byte(`{"key": "value"}`)
	invokeReq, _ := http.NewRequestWithContext(ctx, http.MethodPost,
		testEndpoint()+"/2015-03-31/functions/"+functionName+"/invocations",
		bytes.NewReader(payload))
	invokeReq.Header.Set("Content-Type", "application/json")
	invokeReq.Header.Set("Authorization", lambdaScopeAuthorization)

	invokeResp, err := http.DefaultClient.Do(invokeReq)
	if err != nil {
		t.Fatalf("failed to invoke function: %v", err)
	}
	defer invokeResp.Body.Close()

	if invokeResp.StatusCode != http.StatusOK {
		t.Errorf("unexpected status code: %d", invokeResp.StatusCode)
	}

	respBody, _ := io.ReadAll(invokeResp.Body)

	// Verify response contains our payload.
	var result map[string]any
	if err := json.Unmarshal(respBody, &result); err != nil {
		t.Fatalf("failed to unmarshal response: %v", err)
	}

	if result["statusCode"] != float64(200) {
		t.Errorf("unexpected statusCode in response: %v", result["statusCode"])
	}
}

// TestLambda_FunctionNameAsARN verifies that FunctionName accepts the
// function's full or partial ARN, as the Lambda API does, for lookups,
// updates, Invoke and DeleteFunction.
func TestLambda_FunctionNameAsARN(t *testing.T) {
	mockServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"handled":true}`))
	}))
	t.Cleanup(mockServer.Close)

	client := newLambdaClient(t)
	ctx := t.Context()
	functionName := "test-function-name-as-arn"

	// InvokeEndpoint is a kumo extension, so create the function with a raw request.
	createBody, _ := json.Marshal(map[string]any{
		"FunctionName":   functionName,
		"Runtime":        "python3.12",
		"Role":           "arn:aws:iam::000000000000:role/test-role",
		"Handler":        "index.handler",
		"InvokeEndpoint": mockServer.URL,
		"Code":           map[string]any{"ZipFile": []byte("fake-zip-content")},
	})

	req, _ := http.NewRequestWithContext(ctx, http.MethodPost,
		testEndpoint()+"/2015-03-31/functions", bytes.NewReader(createBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", lambdaScopeAuthorization)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("failed to create function: %v", err)
	}
	resp.Body.Close()

	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("unexpected status code: %d", resp.StatusCode)
	}

	// The test deletes the function by ARN itself; this only cleans up after a failure.
	t.Cleanup(func() {
		_, _ = client.DeleteFunction(context.Background(), &lambda.DeleteFunctionInput{
			FunctionName: aws.String(functionName),
		})
	})

	getOutput, err := client.GetFunction(ctx, &lambda.GetFunctionInput{FunctionName: aws.String(functionName)})
	if err != nil {
		t.Fatal(err)
	}

	functionArn := aws.ToString(getOutput.Configuration.FunctionArn)
	accountID := strings.Split(functionArn, ":")[4]
	partialArn := accountID + ":function:" + functionName

	for _, name := range []string{functionArn, partialArn, functionArn + ":$LATEST"} {
		out, err := client.GetFunction(ctx, &lambda.GetFunctionInput{FunctionName: aws.String(name)})
		if err != nil {
			t.Fatalf("GetFunction(%q): %v", name, err)
		}

		if got := aws.ToString(out.Configuration.FunctionName); got != functionName {
			t.Errorf("GetFunction(%q) resolved to %q, want %q", name, got, functionName)
		}
	}

	if _, err := client.UpdateFunctionConfiguration(ctx, &lambda.UpdateFunctionConfigurationInput{
		FunctionName: aws.String(functionArn),
		Timeout:      aws.Int32(60),
	}); err != nil {
		t.Fatalf("UpdateFunctionConfiguration by ARN: %v", err)
	}

	cfg, err := client.GetFunctionConfiguration(ctx, &lambda.GetFunctionConfigurationInput{FunctionName: aws.String(partialArn)})
	if err != nil {
		t.Fatalf("GetFunctionConfiguration by partial ARN: %v", err)
	}

	if aws.ToInt32(cfg.Timeout) != 60 {
		t.Errorf("Timeout = %d, want 60 after updating by ARN", aws.ToInt32(cfg.Timeout))
	}

	invokeOutput, err := client.Invoke(ctx, &lambda.InvokeInput{
		FunctionName: aws.String(functionArn),
		Payload:      []byte(`{}`),
	})
	if err != nil {
		t.Fatalf("Invoke by ARN: %v", err)
	}

	if got := string(invokeOutput.Payload); got != `{"handled":true}` {
		t.Errorf("Invoke by ARN payload = %s, want the endpoint's response", got)
	}

	// Another account's function is a different function.
	if _, err := client.GetFunction(ctx, &lambda.GetFunctionInput{
		FunctionName: aws.String("111111111111:function:" + functionName),
	}); err == nil {
		t.Error("GetFunction with another account's partial ARN succeeded, want ResourceNotFoundException")
	}

	if _, err := client.DeleteFunction(ctx, &lambda.DeleteFunctionInput{FunctionName: aws.String(functionArn)}); err != nil {
		t.Fatalf("DeleteFunction by ARN: %v", err)
	}

	if _, err := client.GetFunction(ctx, &lambda.GetFunctionInput{FunctionName: aws.String(functionName)}); err == nil {
		t.Error("function still exists after DeleteFunction by ARN")
	}
}

func TestLambda_UpdateFunctionCode(t *testing.T) {
	client := newLambdaClient(t)
	ctx := t.Context()
	functionName := "test-function-update-code"

	// Create function.
	_, err := client.CreateFunction(ctx, &lambda.CreateFunctionInput{
		FunctionName: aws.String(functionName),
		Runtime:      types.RuntimePython312,
		Role:         aws.String("arn:aws:iam::000000000000:role/test-role"),
		Handler:      aws.String("index.handler"),
		Code: &types.FunctionCode{
			ZipFile: []byte("fake-zip-content"),
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteFunction(context.Background(), &lambda.DeleteFunctionInput{
			FunctionName: aws.String(functionName),
		})
	})

	// Update function code.
	updateOutput, err := client.UpdateFunctionCode(ctx, &lambda.UpdateFunctionCodeInput{
		FunctionName: aws.String(functionName),
		ZipFile:      []byte("new-fake-zip-content"),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata", "FunctionArn", "CodeSha256", "LastModified", "RevisionId")).Assert(t.Name()+"_update", updateOutput)
}

func TestLambda_UpdateFunctionConfiguration(t *testing.T) {
	client := newLambdaClient(t)
	ctx := t.Context()
	functionName := "test-function-update-config"

	// Create function.
	_, err := client.CreateFunction(ctx, &lambda.CreateFunctionInput{
		FunctionName: aws.String(functionName),
		Runtime:      types.RuntimePython312,
		Role:         aws.String("arn:aws:iam::000000000000:role/test-role"),
		Handler:      aws.String("index.handler"),
		Code: &types.FunctionCode{
			ZipFile: []byte("fake-zip-content"),
		},
		MemorySize: aws.Int32(128),
		Timeout:    aws.Int32(3),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteFunction(context.Background(), &lambda.DeleteFunctionInput{
			FunctionName: aws.String(functionName),
		})
	})

	// Update function configuration.
	updateOutput, err := client.UpdateFunctionConfiguration(ctx, &lambda.UpdateFunctionConfigurationInput{
		FunctionName: aws.String(functionName),
		MemorySize:   aws.Int32(256),
		Timeout:      aws.Int32(30),
		Description:  aws.String("Updated description"),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata", "FunctionArn", "CodeSha256", "LastModified", "RevisionId")).Assert(t.Name()+"_update", updateOutput)
}

func TestLambda_CreateFunctionIdempotent(t *testing.T) {
	client := newLambdaClient(t)
	ctx := t.Context()
	functionName := "test-function-idempotent"

	// Create function first time.
	_, err := client.CreateFunction(ctx, &lambda.CreateFunctionInput{
		FunctionName: aws.String(functionName),
		Runtime:      types.RuntimePython312,
		Role:         aws.String("arn:aws:iam::000000000000:role/test-role"),
		Handler:      aws.String("index.handler"),
		Code: &types.FunctionCode{
			ZipFile: []byte("fake-zip-content"),
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteFunction(context.Background(), &lambda.DeleteFunctionInput{
			FunctionName: aws.String(functionName),
		})
	})

	// Create function second time (should fail with conflict).
	_, err = client.CreateFunction(ctx, &lambda.CreateFunctionInput{
		FunctionName: aws.String(functionName),
		Runtime:      types.RuntimePython312,
		Role:         aws.String("arn:aws:iam::000000000000:role/test-role"),
		Handler:      aws.String("index.handler"),
		Code: &types.FunctionCode{
			ZipFile: []byte("fake-zip-content"),
		},
	})
	if err == nil {
		t.Error("expected error when creating duplicate function")
	}
}

func TestLambda_EventSourceMapping_CreateAndDelete(t *testing.T) {
	client := newLambdaClient(t)
	ctx := t.Context()
	functionName := "test-esm-create-delete"

	// Create function first.
	_, err := client.CreateFunction(ctx, &lambda.CreateFunctionInput{
		FunctionName: aws.String(functionName),
		Runtime:      types.RuntimePython312,
		Role:         aws.String("arn:aws:iam::000000000000:role/test-role"),
		Handler:      aws.String("index.handler"),
		Code: &types.FunctionCode{
			ZipFile: []byte("fake-zip-content"),
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteFunction(context.Background(), &lambda.DeleteFunctionInput{
			FunctionName: aws.String(functionName),
		})
	})

	// Create event source mapping.
	createOutput, err := client.CreateEventSourceMapping(ctx, &lambda.CreateEventSourceMappingInput{
		FunctionName:   aws.String(functionName),
		EventSourceArn: aws.String("arn:aws:sqs:us-east-1:000000000000:test-queue"),
		BatchSize:      aws.Int32(10),
		Enabled:        aws.Bool(true),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata", "UUID", "FunctionArn", "LastModified", "LastProcessingResult", "EventSourceMappingArn")).Assert(t.Name()+"_create", createOutput)

	// Delete event source mapping.
	deleteOutput, err := client.DeleteEventSourceMapping(context.Background(), &lambda.DeleteEventSourceMappingInput{
		UUID: createOutput.UUID,
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata", "UUID", "FunctionArn", "LastModified", "LastProcessingResult", "EventSourceMappingArn")).Assert(t.Name()+"_delete", deleteOutput)
}

func TestLambda_EventSourceMapping_GetAndUpdate(t *testing.T) {
	client := newLambdaClient(t)
	ctx := t.Context()
	functionName := "test-esm-get-update"

	// Create function first.
	_, err := client.CreateFunction(ctx, &lambda.CreateFunctionInput{
		FunctionName: aws.String(functionName),
		Runtime:      types.RuntimePython312,
		Role:         aws.String("arn:aws:iam::000000000000:role/test-role"),
		Handler:      aws.String("index.handler"),
		Code: &types.FunctionCode{
			ZipFile: []byte("fake-zip-content"),
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteFunction(context.Background(), &lambda.DeleteFunctionInput{
			FunctionName: aws.String(functionName),
		})
	})

	// Create event source mapping.
	createOutput, err := client.CreateEventSourceMapping(ctx, &lambda.CreateEventSourceMappingInput{
		FunctionName:   aws.String(functionName),
		EventSourceArn: aws.String("arn:aws:sqs:us-east-1:000000000000:test-queue"),
		BatchSize:      aws.Int32(10),
		Enabled:        aws.Bool(true),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteEventSourceMapping(context.Background(), &lambda.DeleteEventSourceMappingInput{
			UUID: createOutput.UUID,
		})
	})

	// Get event source mapping.
	getOutput, err := client.GetEventSourceMapping(ctx, &lambda.GetEventSourceMappingInput{
		UUID: createOutput.UUID,
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata", "UUID", "FunctionArn", "LastModified", "LastProcessingResult", "EventSourceMappingArn")).Assert(t.Name()+"_get", getOutput)

	// Update event source mapping.
	updateOutput, err := client.UpdateEventSourceMapping(ctx, &lambda.UpdateEventSourceMappingInput{
		UUID:      createOutput.UUID,
		BatchSize: aws.Int32(50),
		// SQS needs a window for a batch of more than 10.
		MaximumBatchingWindowInSeconds: aws.Int32(1),
		Enabled:                        aws.Bool(false),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata", "UUID", "FunctionArn", "LastModified", "LastProcessingResult", "EventSourceMappingArn")).Assert(t.Name()+"_update", updateOutput)
}

func TestLambda_EventSourceMapping_List(t *testing.T) {
	client := newLambdaClient(t)
	ctx := t.Context()
	functionName := "test-esm-list"

	// Create function first.
	_, err := client.CreateFunction(ctx, &lambda.CreateFunctionInput{
		FunctionName: aws.String(functionName),
		Runtime:      types.RuntimePython312,
		Role:         aws.String("arn:aws:iam::000000000000:role/test-role"),
		Handler:      aws.String("index.handler"),
		Code: &types.FunctionCode{
			ZipFile: []byte("fake-zip-content"),
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteFunction(context.Background(), &lambda.DeleteFunctionInput{
			FunctionName: aws.String(functionName),
		})
	})

	// Create event source mapping.
	createOutput, err := client.CreateEventSourceMapping(ctx, &lambda.CreateEventSourceMappingInput{
		FunctionName:   aws.String(functionName),
		EventSourceArn: aws.String("arn:aws:sqs:us-east-1:000000000000:test-queue-list"),
		BatchSize:      aws.Int32(10),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteEventSourceMapping(context.Background(), &lambda.DeleteEventSourceMappingInput{
			UUID: createOutput.UUID,
		})
	})

	// List event source mappings by function name.
	listOutput, err := client.ListEventSourceMappings(ctx, &lambda.ListEventSourceMappingsInput{
		FunctionName: aws.String(functionName),
	})
	if err != nil {
		t.Fatal(err)
	}

	found := false

	for _, esm := range listOutput.EventSourceMappings {
		if esm.UUID != nil && *esm.UUID == *createOutput.UUID {
			found = true

			break
		}
	}

	if !found {
		t.Errorf("event source mapping %s not found in list", *createOutput.UUID)
	}
}

func TestLambda_EventSourceMapping_FunctionNotFound(t *testing.T) {
	client := newLambdaClient(t)
	ctx := t.Context()

	// Try to create event source mapping for non-existent function.
	_, err := client.CreateEventSourceMapping(ctx, &lambda.CreateEventSourceMappingInput{
		FunctionName:   aws.String("non-existent-function"),
		EventSourceArn: aws.String("arn:aws:sqs:us-east-1:000000000000:test-queue"),
		BatchSize:      aws.Int32(10),
	})
	if err == nil {
		t.Fatal("expected error when creating event source mapping for non-existent function")
	}
}

func TestLambda_GetFunctionConfiguration(t *testing.T) {
	client := newLambdaClient(t)
	ctx := t.Context()
	functionName := "test-function-get-config"

	_, err := client.CreateFunction(ctx, &lambda.CreateFunctionInput{
		FunctionName: aws.String(functionName),
		Runtime:      types.RuntimePython312,
		Role:         aws.String("arn:aws:iam::000000000000:role/test-role"),
		Handler:      aws.String("index.handler"),
		Code: &types.FunctionCode{
			ZipFile: []byte("fake-zip-content"),
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteFunction(context.Background(), &lambda.DeleteFunctionInput{
			FunctionName: aws.String(functionName),
		})
	})

	getOutput, err := client.GetFunctionConfiguration(ctx, &lambda.GetFunctionConfigurationInput{
		FunctionName: aws.String(functionName),
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata", "FunctionArn", "CodeSha256", "LastModified", "RevisionId")).Assert(t.Name(), getOutput)
}

func TestLambda_TagOperations(t *testing.T) {
	client := newLambdaClient(t)
	ctx := t.Context()
	functionName := "test-function-tag-ops"

	// Create function with initial tags.
	createOutput, err := client.CreateFunction(ctx, &lambda.CreateFunctionInput{
		FunctionName: aws.String(functionName),
		Runtime:      types.RuntimePython312,
		Role:         aws.String("arn:aws:iam::000000000000:role/test-role"),
		Handler:      aws.String("index.handler"),
		Code: &types.FunctionCode{
			ZipFile: []byte("fake-zip-content"),
		},
		Tags: map[string]string{
			"Environment": "test",
			"Project":     "kumo",
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	functionArn := createOutput.FunctionArn

	t.Cleanup(func() {
		_, _ = client.DeleteFunction(context.Background(), &lambda.DeleteFunctionInput{
			FunctionName: aws.String(functionName),
		})
	})

	// ListTags should return initial tags.
	listOutput, err := client.ListTags(ctx, &lambda.ListTagsInput{
		Resource: functionArn,
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_list_initial", listOutput)

	// TagResource: add new tags.
	_, err = client.TagResource(ctx, &lambda.TagResourceInput{
		Resource: functionArn,
		Tags: map[string]string{
			"NewTag": "newvalue",
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	// ListTags should include the new tag.
	listOutput, err = client.ListTags(ctx, &lambda.ListTagsInput{
		Resource: functionArn,
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_list_after_add", listOutput)

	// UntagResource: remove a tag.
	_, err = client.UntagResource(ctx, &lambda.UntagResourceInput{
		Resource: functionArn,
		TagKeys:  []string{"NewTag"},
	})
	if err != nil {
		t.Fatal(err)
	}

	// ListTags should not include the removed tag.
	listOutput, err = client.ListTags(ctx, &lambda.ListTagsInput{
		Resource: functionArn,
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_list_after_remove", listOutput)
}

func TestLambda_GetFunctionReturnsTags(t *testing.T) {
	client := newLambdaClient(t)
	ctx := t.Context()
	functionName := "test-function-get-function-tags"

	// The terraform AWS provider reads a function's tags from GetFunction's
	// top-level Tags field, not from ListTags; if GetFunction omits them,
	// every refresh after apply reports the tags as removed.
	_, err := client.CreateFunction(ctx, &lambda.CreateFunctionInput{
		FunctionName: aws.String(functionName),
		Runtime:      types.RuntimePython312,
		Role:         aws.String("arn:aws:iam::000000000000:role/test-role"),
		Handler:      aws.String("index.handler"),
		Code: &types.FunctionCode{
			ZipFile: []byte("fake-zip-content"),
		},
		Tags: map[string]string{
			"Environment": "test",
			"Project":     "kumo",
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteFunction(context.Background(), &lambda.DeleteFunctionInput{
			FunctionName: aws.String(functionName),
		})
	})

	getOutput, err := client.GetFunction(ctx, &lambda.GetFunctionInput{
		FunctionName: aws.String(functionName),
	})
	if err != nil {
		t.Fatal(err)
	}

	want := map[string]string{
		"Environment": "test",
		"Project":     "kumo",
	}
	if !maps.Equal(getOutput.Tags, want) {
		t.Errorf("GetFunction Tags = %v, want %v", getOutput.Tags, want)
	}
}

func TestLambda_LastUpdateStatusSuccessful(t *testing.T) {
	client := newLambdaClient(t)
	ctx := t.Context()
	functionName := "test-function-last-update-status"

	// The terraform AWS provider polls LastUpdateStatus until it reaches
	// Successful after UpdateFunctionConfiguration/UpdateFunctionCode; AWS
	// first sets it to Successful when function creation completes. kumo
	// applies updates synchronously, so it must always report Successful.
	_, err := client.CreateFunction(ctx, &lambda.CreateFunctionInput{
		FunctionName: aws.String(functionName),
		Runtime:      types.RuntimePython312,
		Role:         aws.String("arn:aws:iam::000000000000:role/test-role"),
		Handler:      aws.String("index.handler"),
		Code: &types.FunctionCode{
			ZipFile: []byte("fake-zip-content"),
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteFunction(context.Background(), &lambda.DeleteFunctionInput{
			FunctionName: aws.String(functionName),
		})
	})

	getOutput, err := client.GetFunctionConfiguration(ctx, &lambda.GetFunctionConfigurationInput{
		FunctionName: aws.String(functionName),
	})
	if err != nil {
		t.Fatal(err)
	}

	if getOutput.LastUpdateStatus != types.LastUpdateStatusSuccessful {
		t.Errorf("LastUpdateStatus after create = %q, want %q", getOutput.LastUpdateStatus, types.LastUpdateStatusSuccessful)
	}

	updateOutput, err := client.UpdateFunctionConfiguration(ctx, &lambda.UpdateFunctionConfigurationInput{
		FunctionName: aws.String(functionName),
		Environment: &types.Environment{
			Variables: map[string]string{"APP_ENV": "staging"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	if updateOutput.LastUpdateStatus != types.LastUpdateStatusSuccessful {
		t.Errorf("LastUpdateStatus after update = %q, want %q", updateOutput.LastUpdateStatus, types.LastUpdateStatusSuccessful)
	}
}
