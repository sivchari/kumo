//go:build integration

package integration

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudfront"
	"github.com/aws/aws-sdk-go-v2/service/cloudfront/types"
	"github.com/sivchari/golden"
)

const minimalFunctionSource = `function handler(event) { return event.request; }`

// functionGoldenIgnores hides the per-run values: ETags and timestamps.
var functionGoldenIgnores = golden.WithIgnoreFields("ETag", "CreatedTime", "LastModifiedTime", "ResultMetadata")

// functionCode is the FunctionCode blob; the SDK base64-encodes it on the
// wire.
func functionCode(source string) []byte {
	return []byte(source)
}

func functionConfig() *types.FunctionConfig {
	return &types.FunctionConfig{
		Comment: aws.String("kumo integration test"),
		Runtime: types.FunctionRuntimeCloudfrontJs20,
	}
}

// createFunction creates a function and deletes it on cleanup (with
// whatever DEVELOPMENT ETag it has by then).
func createFunction(t *testing.T, client *cloudfront.Client, name, source string) *cloudfront.CreateFunctionOutput {
	t.Helper()

	created, err := client.CreateFunction(t.Context(), &cloudfront.CreateFunctionInput{
		Name:           aws.String(name),
		FunctionCode:   functionCode(source),
		FunctionConfig: functionConfig(),
	})
	if err != nil {
		t.Fatalf("CreateFunction: %v", err)
	}

	t.Cleanup(func() { cleanupFunction(t, client, name) })

	return created
}

func cleanupFunction(t *testing.T, client *cloudfront.Client, name string) {
	t.Helper()

	describe, err := client.DescribeFunction(context.Background(), &cloudfront.DescribeFunctionInput{
		Name: aws.String(name),
	})
	if err != nil {
		return
	}

	_, _ = client.DeleteFunction(context.Background(), &cloudfront.DeleteFunctionInput{
		Name:    aws.String(name),
		IfMatch: describe.ETag,
	})
}

func TestCloudFrontFunctions_CreateFunction(t *testing.T) {
	t.Parallel()

	client := newCloudFrontClient(t)
	name := "kumo-create-fn"

	result := createFunction(t, client, name, minimalFunctionSource)

	if aws.ToString(result.Location) != "/2020-05-31/function/"+name || aws.ToString(result.ETag) == "" {
		t.Errorf("Location = %q, ETag = %q", aws.ToString(result.Location), aws.ToString(result.ETag))
	}

	golden.New(t, golden.WithIgnoreFields("ETag", "Location", "CreatedTime", "LastModifiedTime", "ResultMetadata")).Assert(t.Name(), result)
}

func TestCloudFrontFunctions_Tagging(t *testing.T) {
	t.Parallel()

	client := newCloudFrontClient(t)
	ctx := t.Context()
	name := "kumo-tagged-fn"

	created := createFunction(t, client, name, minimalFunctionSource)
	arn := created.FunctionSummary.FunctionMetadata.FunctionARN

	if _, err := client.TagResource(ctx, &cloudfront.TagResourceInput{
		Resource: arn,
		Tags:     &types.Tags{Items: []types.Tag{{Key: aws.String("env"), Value: aws.String("test")}, {Key: aws.String("team"), Value: aws.String("edge")}}},
	}); err != nil {
		t.Fatalf("TagResource: %v", err)
	}

	if _, err := client.UntagResource(ctx, &cloudfront.UntagResourceInput{
		Resource: arn,
		TagKeys:  &types.TagKeys{Items: []string{"team"}},
	}); err != nil {
		t.Fatalf("UntagResource: %v", err)
	}

	tags, err := client.ListTagsForResource(ctx, &cloudfront.ListTagsForResourceInput{Resource: arn})
	if err != nil {
		t.Fatalf("ListTagsForResource: %v", err)
	}

	if len(tags.Tags.Items) != 1 || aws.ToString(tags.Tags.Items[0].Key) != "env" || aws.ToString(tags.Tags.Items[0].Value) != "test" {
		t.Errorf("tags = %+v", tags.Tags.Items)
	}
}

func TestCloudFrontFunctions_DescribeFunction(t *testing.T) {
	t.Parallel()

	client := newCloudFrontClient(t)
	ctx := t.Context()
	name := "kumo-describe-fn"

	created := createFunction(t, client, name, minimalFunctionSource)

	described, err := client.DescribeFunction(ctx, &cloudfront.DescribeFunctionInput{
		Name: aws.String(name),
	})
	if err != nil {
		t.Fatal(err)
	}

	if aws.ToString(described.ETag) != aws.ToString(created.ETag) {
		t.Errorf("DescribeFunction ETag = %q, want the CreateFunction ETag %q", aws.ToString(described.ETag), aws.ToString(created.ETag))
	}

	golden.New(t, functionGoldenIgnores).Assert(t.Name(), described)

	_, err = client.DescribeFunction(ctx, &cloudfront.DescribeFunctionInput{
		Name:  aws.String(name),
		Stage: types.FunctionStageLive,
	})
	assertCloudFrontAPIError(t, err, "NoSuchFunctionExists", http.StatusNotFound)
}

func TestCloudFrontFunctions_GetFunction(t *testing.T) {
	t.Parallel()

	client := newCloudFrontClient(t)
	name := "kumo-get-fn"

	createFunction(t, client, name, minimalFunctionSource)

	got, err := client.GetFunction(t.Context(), &cloudfront.GetFunctionInput{
		Name: aws.String(name),
	})
	if err != nil {
		t.Fatal(err)
	}

	if string(got.FunctionCode) != minimalFunctionSource {
		t.Errorf("FunctionCode = %q, want %q", got.FunctionCode, minimalFunctionSource)
	}

	golden.New(t, golden.WithIgnoreFields(
		"ETag",
		"ResultMetadata",
	)).Assert(t.Name(), got)
}

func TestCloudFrontFunctions_ListFunctions(t *testing.T) {
	t.Parallel()

	client := newCloudFrontClient(t)
	name := "kumo-list-fn"

	createFunction(t, client, name, minimalFunctionSource)

	listed, err := client.ListFunctions(t.Context(), &cloudfront.ListFunctionsInput{
		Stage: types.FunctionStageDevelopment,
	})
	if err != nil {
		t.Fatal(err)
	}

	found := false

	for _, item := range listed.FunctionList.Items {
		if aws.ToString(item.Name) == name {
			found = true
		}
	}

	if !found {
		t.Fatalf("ListFunctions did not return %s", name)
	}
}

func TestCloudFrontFunctions_ListFunctionsWithoutStage(t *testing.T) {
	t.Parallel()

	client := newCloudFrontClient(t)
	name := "kumo-list-stages-fn"

	publishFunction(t, client, name)

	// One item per page, so the two stages of the function are on
	// different pages.
	var stages []types.FunctionStage

	input := &cloudfront.ListFunctionsInput{MaxItems: aws.Int32(1)}

	for {
		listed, err := client.ListFunctions(t.Context(), input)
		if err != nil {
			t.Fatal(err)
		}

		for _, item := range listed.FunctionList.Items {
			if aws.ToString(item.Name) == name {
				stages = append(stages, item.FunctionMetadata.Stage)
			}
		}

		if aws.ToString(listed.FunctionList.NextMarker) == "" {
			break
		}

		input.Marker = listed.FunctionList.NextMarker
	}

	want := []types.FunctionStage{types.FunctionStageDevelopment, types.FunctionStageLive}
	if !slices.Equal(stages, want) {
		t.Errorf("stages = %v, want %v", stages, want)
	}
}

func TestCloudFrontFunctions_UpdateFunction(t *testing.T) {
	t.Parallel()

	client := newCloudFrontClient(t)
	ctx := t.Context()
	name := "kumo-update-fn"

	created := createFunction(t, client, name, minimalFunctionSource)

	updatedConfig := functionConfig()
	updatedConfig.Comment = aws.String("kumo integration test (updated)")

	result, err := client.UpdateFunction(ctx, &cloudfront.UpdateFunctionInput{
		Name:           aws.String(name),
		IfMatch:        created.ETag,
		FunctionCode:   functionCode(`function handler(event) { return event.response; }`),
		FunctionConfig: updatedConfig,
	})
	if err != nil {
		t.Fatal(err)
	}

	// The SDK reads UpdateFunction's ETag from the ETtag header.
	if aws.ToString(result.ETag) == "" || aws.ToString(result.ETag) == aws.ToString(created.ETag) {
		t.Errorf("UpdateFunction ETag = %q, want a new ETag", aws.ToString(result.ETag))
	}

	golden.New(t, functionGoldenIgnores).Assert(t.Name(), result)

	_, err = client.UpdateFunction(ctx, &cloudfront.UpdateFunctionInput{
		Name:           aws.String(name),
		IfMatch:        created.ETag,
		FunctionCode:   functionCode(minimalFunctionSource),
		FunctionConfig: updatedConfig,
	})
	assertCloudFrontAPIError(t, err, "PreconditionFailed", http.StatusPreconditionFailed)
}

func TestCloudFrontFunctions_PublishFunction(t *testing.T) {
	t.Parallel()

	client := newCloudFrontClient(t)
	ctx := t.Context()
	name := "kumo-publish-fn"

	created := createFunction(t, client, name, minimalFunctionSource)

	result, err := client.PublishFunction(ctx, &cloudfront.PublishFunctionInput{
		Name:    aws.String(name),
		IfMatch: created.ETag,
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, functionGoldenIgnores).Assert(t.Name(), result)

	// Publishing leaves the DEVELOPMENT ETag as it was and gives LIVE the
	// same ETag.
	for _, stage := range []types.FunctionStage{types.FunctionStageDevelopment, types.FunctionStageLive} {
		described, err := client.DescribeFunction(ctx, &cloudfront.DescribeFunctionInput{Name: aws.String(name), Stage: stage})
		if err != nil {
			t.Fatalf("DescribeFunction(%s): %v", stage, err)
		}

		if aws.ToString(described.ETag) != aws.ToString(created.ETag) {
			t.Errorf("%s ETag = %q, want %q", stage, aws.ToString(described.ETag), aws.ToString(created.ETag))
		}
	}
}

func TestCloudFrontFunctions_TestFunction(t *testing.T) {
	t.Parallel()

	client := newCloudFrontClient(t)
	ctx := t.Context()
	name := "kumo-test-fn"

	created := createFunction(t, client, name, `function handler(event) {
	console.log("uri " + event.request.uri);
	event.request.headers["x-kumo"] = { value: "1" };
	return event.request;
}`)

	eventObject := []byte(`{"version":"1.0","context":{"distributionId":"E1"},"viewer":{"ip":"1.2.3.4"},"request":{"uri":"/index.html","method":"GET","headers":{},"cookies":{},"querystring":{}}}`)

	result, err := client.TestFunction(ctx, &cloudfront.TestFunctionInput{
		Name:        aws.String(name),
		IfMatch:     created.ETag,
		EventObject: eventObject,
		Stage:       types.FunctionStageDevelopment,
	})
	if err != nil {
		t.Fatal(err)
	}

	tr := result.TestResult
	// CloudFront returns an empty message rather than none.
	if tr.FunctionErrorMessage == nil || *tr.FunctionErrorMessage != "" {
		t.Fatalf("FunctionErrorMessage = %q (missing: %t), want an empty string", aws.ToString(tr.FunctionErrorMessage), tr.FunctionErrorMessage == nil)
	}

	if out := aws.ToString(tr.FunctionOutput); !strings.HasPrefix(out, `{"request":{`) || !strings.Contains(out, `"x-kumo":{"value":"1"}`) || !strings.Contains(out, `"/index.html"`) {
		t.Errorf("FunctionOutput = %s", out)
	}

	if len(tr.FunctionExecutionLogs) != 1 || tr.FunctionExecutionLogs[0] != "uri /index.html" {
		t.Errorf("FunctionExecutionLogs = %q", tr.FunctionExecutionLogs)
	}

	golden.New(t, functionGoldenIgnores).Assert(t.Name(), result)

	_, err = client.TestFunction(ctx, &cloudfront.TestFunctionInput{
		Name:        aws.String(name),
		IfMatch:     aws.String("Estale"),
		EventObject: eventObject,
	})
	assertCloudFrontAPIError(t, err, "PreconditionFailed", http.StatusPreconditionFailed)

	_, err = client.TestFunction(ctx, &cloudfront.TestFunctionInput{
		Name:        aws.String(name),
		IfMatch:     aws.String(""),
		EventObject: eventObject,
	})
	assertCloudFrontAPIError(t, err, "InvalidIfMatchVersion", http.StatusBadRequest)

	// FunctionEventObject is at most 40960 bytes.
	_, err = client.TestFunction(ctx, &cloudfront.TestFunctionInput{
		Name:        aws.String(name),
		IfMatch:     created.ETag,
		EventObject: []byte(`{"pad":"` + strings.Repeat("x", 40960) + `"}`),
	})
	assertCloudFrontAPIError(t, err, "InvalidArgument", http.StatusBadRequest)
}

func TestCloudFrontFunctions_CodeSizeLimit(t *testing.T) {
	t.Parallel()

	const maxCodeBytes = 10 * 1024

	client := newCloudFrontClient(t)
	ctx := t.Context()
	name := "kumo-size-fn"

	largest := minimalFunctionSource + "//" + strings.Repeat("x", maxCodeBytes-len(minimalFunctionSource)-len("//"))
	created := createFunction(t, client, name, largest)

	_, err := client.CreateFunction(ctx, &cloudfront.CreateFunctionInput{
		Name:           aws.String(name + "-too-large"),
		FunctionCode:   functionCode(largest + "x"),
		FunctionConfig: functionConfig(),
	})
	assertCloudFrontAPIError(t, err, "FunctionSizeLimitExceeded", http.StatusRequestEntityTooLarge)

	_, err = client.UpdateFunction(ctx, &cloudfront.UpdateFunctionInput{
		Name:           aws.String(name),
		IfMatch:        created.ETag,
		FunctionCode:   functionCode(largest + "x"),
		FunctionConfig: functionConfig(),
	})
	assertCloudFrontAPIError(t, err, "FunctionSizeLimitExceeded", http.StatusRequestEntityTooLarge)
}

// publishFunction creates and publishes a function and returns its ARN.
func publishFunction(t *testing.T, client *cloudfront.Client, name string) *string {
	t.Helper()

	created := createFunction(t, client, name, minimalFunctionSource)

	if _, err := client.PublishFunction(t.Context(), &cloudfront.PublishFunctionInput{Name: aws.String(name), IfMatch: created.ETag}); err != nil {
		t.Fatalf("PublishFunction: %v", err)
	}

	return created.FunctionSummary.FunctionMetadata.FunctionARN
}

func functionAssociations(arn *string, eventType types.EventType) *types.FunctionAssociations {
	return &types.FunctionAssociations{Quantity: aws.Int32(1), Items: []types.FunctionAssociation{{FunctionARN: arn, EventType: eventType}}}
}

func TestCloudFrontFunctions_CacheBehaviorAssociations(t *testing.T) {
	client := newCloudFrontClient(t)
	ctx := t.Context()

	requestARN := publishFunction(t, client, "kumo-assoc-request-fn")
	responseARN := publishFunction(t, client, "kumo-assoc-response-fn")

	ordered := apiCacheBehavior(apiPathPattern, "assets")
	ordered.FunctionAssociations = functionAssociations(responseARN, types.EventTypeViewerResponse)

	config := &types.DistributionConfig{
		CallerReference: aws.String(uniqueName("test-cf-function-associations")),
		Comment:         aws.String("function associations"),
		Enabled:         aws.Bool(true),
		Origins:         &types.Origins{Quantity: aws.Int32(1), Items: []types.Origin{customOrigin("assets", "assets.example.com")}},
		DefaultCacheBehavior: &types.DefaultCacheBehavior{
			TargetOriginId:       aws.String("assets"),
			ViewerProtocolPolicy: types.ViewerProtocolPolicyRedirectToHttps,
			CachePolicyId:        aws.String(cachingDisabledID),
			FunctionAssociations: functionAssociations(requestARN, types.EventTypeViewerRequest),
		},
		CacheBehaviors: &types.CacheBehaviors{Quantity: aws.Int32(1), Items: []types.CacheBehavior{ordered}},
	}

	created, err := client.CreateDistribution(ctx, &cloudfront.CreateDistributionInput{DistributionConfig: config})
	if err != nil {
		t.Fatalf("CreateDistribution: %v", err)
	}

	// Registered after the functions' cleanups, so it runs first.
	t.Cleanup(func() {
		_, _ = client.DeleteDistribution(context.Background(), &cloudfront.DeleteDistributionInput{Id: created.Distribution.Id, IfMatch: created.ETag})
	})

	got, err := client.GetDistributionConfig(ctx, &cloudfront.GetDistributionConfigInput{Id: created.Distribution.Id})
	if err != nil {
		t.Fatalf("GetDistributionConfig: %v", err)
	}

	golden.New(t, cacheBehaviorGoldenIgnores).Assert(t.Name()+"_config", got)

	described, err := client.DescribeFunction(ctx, &cloudfront.DescribeFunctionInput{Name: aws.String("kumo-assoc-request-fn")})
	if err != nil {
		t.Fatalf("DescribeFunction: %v", err)
	}

	if status := aws.ToString(described.FunctionSummary.Status); status != "DEPLOYED" {
		t.Errorf("Status of an associated function = %q, want DEPLOYED", status)
	}

	_, err = client.DeleteFunction(ctx, &cloudfront.DeleteFunctionInput{Name: aws.String("kumo-assoc-request-fn"), IfMatch: described.ETag})
	assertCloudFrontAPIError(t, err, "FunctionInUse", http.StatusConflict)

	config.CallerReference = aws.String(uniqueName("test-cf-function-associations-invalid"))
	config.DefaultCacheBehavior.FunctionAssociations = functionAssociations(requestARN, types.EventTypeOriginRequest)

	_, err = client.CreateDistribution(ctx, &cloudfront.CreateDistributionInput{DistributionConfig: config})
	assertCloudFrontAPIError(t, err, "InvalidFunctionAssociation", http.StatusBadRequest)
}

func TestCloudFrontFunctions_DeleteFunction(t *testing.T) {
	t.Parallel()

	client := newCloudFrontClient(t)
	ctx := t.Context()
	name := "kumo-delete-fn"

	created, err := client.CreateFunction(ctx, &cloudfront.CreateFunctionInput{
		Name:           aws.String(name),
		FunctionCode:   functionCode(minimalFunctionSource),
		FunctionConfig: functionConfig(),
	})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := client.DeleteFunction(ctx, &cloudfront.DeleteFunctionInput{
		Name:    aws.String(name),
		IfMatch: created.ETag,
	}); err != nil {
		t.Fatal(err)
	}

	_, err = client.DescribeFunction(ctx, &cloudfront.DescribeFunctionInput{
		Name: aws.String(name),
	})
	assertCloudFrontAPIError(t, err, "NoSuchFunctionExists", http.StatusNotFound)
}
