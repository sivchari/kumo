//go:build integration

package integration

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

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

// The values a function is created and changed with read back, and a deleted
// function is gone.
func TestLambda_FunctionLifecycle(t *testing.T) {
	client := newLambdaClient(t)
	ctx := t.Context()
	name := aws.String("test-function-lifecycle")
	assert := golden.New(t, golden.WithIgnoreFields("ResultMetadata", "FunctionArn", "LastModified", "RevisionId", "Location"))

	create := &lambda.CreateFunctionInput{
		FunctionName: name,
		Runtime:      types.RuntimePython312,
		Role:         aws.String("arn:aws:iam::000000000000:role/test-role"),
		Handler:      aws.String("index.handler"),
		Code:         &types.FunctionCode{ZipFile: []byte("fake-zip-content")},
		Description:  aws.String("created"),
		Environment:  &types.Environment{Variables: map[string]string{"STAGE": "dev"}},
		Tags:         map[string]string{"team": "a"},
	}

	created, err := client.CreateFunction(ctx, create)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteFunction(context.Background(), &lambda.DeleteFunctionInput{FunctionName: name})
	})

	assert.Assert(t.Name()+"_create", created)

	_, err = client.CreateFunction(ctx, create)
	assert.Assert(t.Name()+"_duplicate", errorShape(t, err))

	got, err := client.GetFunction(ctx, &lambda.GetFunctionInput{FunctionName: name})
	if err != nil {
		t.Fatal(err)
	}

	assert.Assert(t.Name()+"_get", got)

	configured, err := client.UpdateFunctionConfiguration(ctx, &lambda.UpdateFunctionConfigurationInput{
		FunctionName: name,
		Runtime:      types.RuntimePython313,
		Role:         aws.String("arn:aws:iam::000000000000:role/other-role"),
		Handler:      aws.String("main.handler"),
		Description:  aws.String("configured"),
		Timeout:      aws.Int32(30),
		MemorySize:   aws.Int32(256),
		Environment:  &types.Environment{Variables: map[string]string{"STAGE": "prod"}},
	})
	if err != nil {
		t.Fatal(err)
	}

	assert.Assert(t.Name()+"_configure", configured)

	if aws.ToString(configured.RevisionId) == aws.ToString(created.RevisionId) {
		t.Errorf("RevisionId stayed %s over a configuration change", aws.ToString(created.RevisionId))
	}

	// Terraform and the CLI read LastModified in this layout.
	for _, modified := range []*string{got.Configuration.LastModified, configured.LastModified} {
		if _, err := time.Parse("2006-01-02T15:04:05.000-0700", aws.ToString(modified)); err != nil {
			t.Errorf("LastModified: %v", err)
		}
	}

	// What a later update leaves out stays as it was.
	timeoutOnly, err := client.UpdateFunctionConfiguration(ctx, &lambda.UpdateFunctionConfigurationInput{
		FunctionName: name,
		Timeout:      aws.Int32(60),
	})
	if err != nil {
		t.Fatal(err)
	}

	assert.Assert(t.Name()+"_timeout_only", timeoutOnly)

	// An empty value is a value, not one left out.
	cleared, err := client.UpdateFunctionConfiguration(ctx, &lambda.UpdateFunctionConfigurationInput{
		FunctionName: name,
		Description:  aws.String(""),
	})
	if err != nil {
		t.Fatal(err)
	}

	if got := aws.ToString(cleared.Description); got != "" {
		t.Errorf("Description = %q after clearing it", got)
	}

	// Terraform reads what kumo does not configure, too.
	signing, err := client.GetFunctionCodeSigningConfig(ctx, &lambda.GetFunctionCodeSigningConfigInput{FunctionName: name})
	if err != nil {
		t.Fatal(err)
	}

	invokeConfigs, err := client.ListFunctionEventInvokeConfigs(ctx, &lambda.ListFunctionEventInvokeConfigsInput{FunctionName: name})
	if err != nil {
		t.Fatal(err)
	}

	if signing.CodeSigningConfigArn != nil || len(invokeConfigs.FunctionEventInvokeConfigs) != 0 {
		t.Errorf("code signing = %v, event invoke configs = %v; want none",
			aws.ToString(signing.CodeSigningConfigArn), invokeConfigs.FunctionEventInvokeConfigs)
	}

	code, err := client.UpdateFunctionCode(ctx, &lambda.UpdateFunctionCodeInput{
		FunctionName:  name,
		ZipFile:       []byte("new-fake-zip-content"),
		Architectures: []types.Architecture{types.ArchitectureArm64},
	})
	if err != nil {
		t.Fatal(err)
	}

	assert.Assert(t.Name()+"_code", code)

	remove := &lambda.DeleteFunctionInput{FunctionName: name}
	if _, err := client.DeleteFunction(ctx, remove); err != nil {
		t.Fatal(err)
	}

	_, getErr := client.GetFunction(ctx, &lambda.GetFunctionInput{FunctionName: name})
	_, deleteErr := client.DeleteFunction(ctx, remove)

	assert.Assert(t.Name()+"_deleted", map[string]any{"get": errorShape(t, getErr), "delete": errorShape(t, deleteErr)})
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

// Invoke tells a call that never reached a function from one whose function
// failed, and DryRun reaches no function.
func TestLambda_Invoke(t *testing.T) {
	client := newLambdaClient(t)
	ctx := t.Context()

	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-Amz-Function-Error", "Unhandled")
		_, _ = w.Write([]byte(`{"errorMessage":"boom"}`))
	}))
	t.Cleanup(failing.Close)

	silent := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	t.Cleanup(silent.Close)

	idle, broken, quiet := uniqueName("invoke-idle"), uniqueName("invoke-broken"), uniqueName("invoke-quiet")
	createMappingFunction(t, client, idle)
	createLambdaWithEndpoint(t, broken, failing.URL)
	createLambdaWithEndpoint(t, quiet, silent.URL)

	once := func(o *lambda.Options) { o.RetryMaxAttempts = 1 }
	invoke := func(name string, invocationType types.InvocationType) (*lambda.InvokeOutput, error) {
		return client.Invoke(ctx, &lambda.InvokeInput{FunctionName: aws.String(name), InvocationType: invocationType}, once)
	}

	_, noBackendErr := invoke(idle, types.InvocationTypeRequestResponse)
	_, missingErr := invoke(uniqueName("invoke-missing"), types.InvocationTypeRequestResponse)
	_, typeErr := invoke(broken, "Sometimes")

	dryRun, err := invoke(broken, types.InvocationTypeDryRun)
	if err != nil {
		t.Fatal(err)
	}

	failed, err := invoke(broken, types.InvocationTypeRequestResponse)
	if err != nil {
		t.Fatal(err)
	}

	empty, err := invoke(quiet, types.InvocationTypeRequestResponse)
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name(), map[string]any{
		"noBackend":     errorShape(t, noBackendErr),
		"missing":       errorShape(t, missingErr),
		"unknownType":   errorShape(t, typeErr),
		"dryRun":        []any{dryRun.StatusCode, string(dryRun.Payload)},
		"functionError": []string{aws.ToString(failed.FunctionError), string(failed.Payload)},
		"emptyResponse": string(empty.Payload),
	})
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

	createLambdaWithEndpoint(t, functionName, mockServer.URL)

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

	// Another account's or region's function is a different function.
	for _, name := range []string{
		"111111111111:function:" + functionName,
		"arn:aws:lambda:eu-west-3:" + accountID + ":function:" + functionName,
	} {
		_, err := client.GetFunction(ctx, &lambda.GetFunctionInput{FunctionName: aws.String(name)})
		assertAPIErrorCode(t, err, "ResourceNotFoundException")
	}

	if _, err := client.DeleteFunction(ctx, &lambda.DeleteFunctionInput{FunctionName: aws.String(functionArn)}); err != nil {
		t.Fatalf("DeleteFunction by ARN: %v", err)
	}

	_, err = client.GetFunction(ctx, &lambda.GetFunctionInput{FunctionName: aws.String(functionName)})
	assertAPIErrorCode(t, err, "ResourceNotFoundException")
}

// A mapping reads back as created and changed, is listed by its event source,
// and is gone once deleted.
func TestLambda_EventSourceMappingLifecycle(t *testing.T) {
	client := newLambdaClient(t)
	ctx := t.Context()
	functionName := "test-esm-lifecycle"
	queue := aws.String("arn:aws:sqs:us-east-1:000000000000:test-esm-lifecycle")
	assert := golden.New(t, golden.WithIgnoreFields("ResultMetadata", "UUID", "FunctionArn", "LastModified", "EventSourceMappingArn"))

	create := &lambda.CreateEventSourceMappingInput{FunctionName: aws.String(functionName), EventSourceArn: queue}

	_, err := client.CreateEventSourceMapping(ctx, create)
	assert.Assert(t.Name()+"_missing_function", errorShape(t, err))

	createMappingFunction(t, client, functionName)

	created, err := client.CreateEventSourceMapping(ctx, create)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteEventSourceMapping(context.Background(), &lambda.DeleteEventSourceMappingInput{UUID: created.UUID})
	})

	assert.Assert(t.Name()+"_create", created)

	other, err := client.CreateEventSourceMapping(ctx, &lambda.CreateEventSourceMappingInput{
		FunctionName:   aws.String(functionName),
		EventSourceArn: aws.String(aws.ToString(queue) + "-other"),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteEventSourceMapping(context.Background(), &lambda.DeleteEventSourceMappingInput{UUID: other.UUID})
	})

	// A UUID made from the clock repeats its middle groups from one mapping to the next.
	if a, b := aws.ToString(created.UUID), aws.ToString(other.UUID); a[9:23] == b[9:23] {
		t.Errorf("UUIDs %s and %s share their middle groups, want random UUIDs", a, b)
	}

	moved := functionName + "-moved"
	createMappingFunction(t, client, moved)

	if _, err := client.UpdateEventSourceMapping(ctx, &lambda.UpdateEventSourceMappingInput{
		UUID:         created.UUID,
		FunctionName: aws.String(moved),
		BatchSize:    aws.Int32(50),
		// SQS needs a window for a batch of more than 10.
		MaximumBatchingWindowInSeconds: aws.Int32(1),
		Enabled:                        aws.Bool(false),
	}); err != nil {
		t.Fatal(err)
	}

	got, err := client.GetEventSourceMapping(ctx, &lambda.GetEventSourceMappingInput{UUID: created.UUID})
	if err != nil {
		t.Fatal(err)
	}

	assert.Assert(t.Name()+"_updated", got)

	if arn := aws.ToString(got.FunctionArn); !strings.HasSuffix(arn, ":function:"+moved) {
		t.Errorf("FunctionArn = %s after moving the mapping to %s", arn, moved)
	}

	ofQueue, err := client.ListEventSourceMappings(ctx, &lambda.ListEventSourceMappingsInput{EventSourceArn: queue})
	if err != nil {
		t.Fatal(err)
	}

	if len(ofQueue.EventSourceMappings) != 1 || aws.ToString(ofQueue.EventSourceMappings[0].UUID) != aws.ToString(created.UUID) {
		t.Errorf("by event source: %d mappings, want the one of the queue", len(ofQueue.EventSourceMappings))
	}

	deleted, err := client.DeleteEventSourceMapping(ctx, &lambda.DeleteEventSourceMappingInput{UUID: created.UUID})
	if err != nil {
		t.Fatal(err)
	}

	assert.Assert(t.Name()+"_delete", deleted)

	_, err = client.GetEventSourceMapping(ctx, &lambda.GetEventSourceMappingInput{UUID: created.UUID})
	assert.Assert(t.Name()+"_deleted", errorShape(t, err))
}

// Statements are added with their conditions, read back as the policy document
// and removed one at a time.
func TestLambda_Permissions(t *testing.T) {
	client := newLambdaClient(t)
	ctx := t.Context()
	name := aws.String("test-function-permissions")
	createMappingFunction(t, client, *name)

	assert := golden.New(t, golden.WithIgnoreFields("ResultMetadata", "RevisionId"))

	add := &lambda.AddPermissionInput{
		FunctionName:  name,
		StatementId:   aws.String("from-bucket"),
		Action:        aws.String("lambda:InvokeFunction"),
		Principal:     aws.String("s3.amazonaws.com"),
		SourceArn:     aws.String("arn:aws:s3:::source-bucket"),
		SourceAccount: aws.String("000000000000"),
	}

	added, err := client.AddPermission(ctx, add)
	if err != nil {
		t.Fatal(err)
	}

	assert.Assert(t.Name()+"_add", added)

	url := &lambda.AddPermissionInput{
		FunctionName:        name,
		StatementId:         aws.String("public-url"),
		Action:              aws.String("lambda:InvokeFunctionUrl"),
		Principal:           aws.String("*"),
		FunctionUrlAuthType: types.FunctionUrlAuthTypeNone,
	}
	if _, err := client.AddPermission(ctx, url); err != nil {
		t.Fatal(err)
	}

	both, err := client.GetPolicy(ctx, &lambda.GetPolicyInput{FunctionName: name})
	if err != nil {
		t.Fatal(err)
	}

	assert.Assert(t.Name()+"_policy", both)

	url.StatementId, url.FunctionUrlAuthType = aws.String("bad-auth-type"), "MAYBE"
	_, authTypeErr := client.AddPermission(ctx, url)

	remove := &lambda.RemovePermissionInput{FunctionName: name, StatementId: add.StatementId}
	if _, err := client.RemovePermission(ctx, remove); err != nil {
		t.Fatal(err)
	}

	_, removedTwiceErr := client.RemovePermission(ctx, remove)

	left, err := client.GetPolicy(ctx, &lambda.GetPolicyInput{FunctionName: name})
	if err != nil {
		t.Fatal(err)
	}

	assert.Assert(t.Name()+"_policy_after_remove", left)

	remove.StatementId = aws.String("public-url")
	if _, err := client.RemovePermission(ctx, remove); err != nil {
		t.Fatal(err)
	}

	_, noPolicyErr := client.GetPolicy(ctx, &lambda.GetPolicyInput{FunctionName: name})

	assert.Assert(t.Name()+"_refused", map[string]any{
		"unknownAuthType": errorShape(t, authTypeErr),
		"removedTwice":    errorShape(t, removedTwiceErr),
		"noStatements":    errorShape(t, noPolicyErr),
	})
}

// Every principal form and every input that narrows a grant is in the policy
// document, in the shape aws_lambda_permission reads back.
func TestLambda_PermissionStatements(t *testing.T) {
	client := newLambdaClient(t)
	name := aws.String("test-function-permission-statements")
	createMappingFunction(t, client, *name)

	const role = "arn:aws:iam::123456789012:role/invoker"

	tests := []struct {
		sid       string
		input     lambda.AddPermissionInput
		principal string
		condition string
	}{
		{
			sid:       "everyone",
			input:     lambda.AddPermissionInput{Principal: aws.String("*")},
			principal: `"*"`,
			condition: `null`,
		},
		{
			sid:       "account",
			input:     lambda.AddPermissionInput{Principal: aws.String("123456789012")},
			principal: `{"AWS":"arn:aws:iam::123456789012:root"}`,
			condition: `null`,
		},
		{
			sid:       "role",
			input:     lambda.AddPermissionInput{Principal: aws.String(role)},
			principal: `{"AWS":"` + role + `"}`,
			condition: `null`,
		},
		{
			sid:       "organization",
			input:     lambda.AddPermissionInput{Principal: aws.String("*"), PrincipalOrgID: aws.String("o-a1b2c3d4e5")},
			principal: `"*"`,
			condition: `{"StringEquals":{"aws:PrincipalOrgID":"o-a1b2c3d4e5"}}`,
		},
		{
			sid: "alexa",
			input: lambda.AddPermissionInput{
				Principal:        aws.String("alexa-appkit.amazon.com"),
				EventSourceToken: aws.String("amzn1.ask.skill.example"),
			},
			principal: `{"Service":"alexa-appkit.amazon.com"}`,
			condition: `{"StringEquals":{"lambda:EventSourceToken":"amzn1.ask.skill.example"}}`,
		},
		{
			sid:       "through-url",
			input:     lambda.AddPermissionInput{Principal: aws.String("*"), InvokedViaFunctionUrl: aws.Bool(true)},
			principal: `"*"`,
			condition: `{"Bool":{"lambda:InvokedViaFunctionUrl":"true"}}`,
		},
	}

	for _, tt := range tests {
		tt.input.FunctionName, tt.input.StatementId = name, aws.String(tt.sid)
		tt.input.Action = aws.String("lambda:InvokeFunction")

		if _, err := client.AddPermission(t.Context(), &tt.input); err != nil {
			t.Fatalf("AddPermission %s: %v", tt.sid, err)
		}
	}

	out, err := client.GetPolicy(t.Context(), &lambda.GetPolicyInput{FunctionName: name})
	if err != nil {
		t.Fatal(err)
	}

	var policy struct {
		Statement []struct {
			Sid       string
			Principal json.RawMessage
			Condition json.RawMessage
		}
	}
	if err := json.Unmarshal([]byte(aws.ToString(out.Policy)), &policy); err != nil {
		t.Fatal(err)
	}

	got := make(map[string]string, len(policy.Statement))
	for _, stmt := range policy.Statement {
		condition := cmp.Or(string(stmt.Condition), "null")
		got[stmt.Sid] = string(stmt.Principal) + " " + condition
	}

	for _, tt := range tests {
		if want := tt.principal + " " + tt.condition; got[tt.sid] != want {
			t.Errorf("%s: principal and condition = %s, want %s", tt.sid, got[tt.sid], want)
		}
	}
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
