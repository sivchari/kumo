//go:build integration

package integration

import (
	"errors"
	"maps"
	"net/http"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/apigateway"
	"github.com/aws/aws-sdk-go-v2/service/apigateway/types"
	"github.com/aws/smithy-go"
)

// replaceOp returns a patch operation that sets path to value.
func replaceOp(path, value string) types.PatchOperation {
	return types.PatchOperation{Op: types.OpReplace, Path: aws.String(path), Value: aws.String(value)}
}

// requireAPIError fails the test unless err is the API error called code.
func requireAPIError(t *testing.T, err error, code string) {
	t.Helper()

	var apiErr smithy.APIError
	if !errors.As(err, &apiErr) || apiErr.ErrorCode() != code {
		t.Fatalf("err = %v, want %s", err, code)
	}
}

// Updating a REST API changes what the operations name, and nothing when one of
// them cannot be applied.
// https://docs.aws.amazon.com/apigateway/latest/api/patch-operations.html
func TestAPIGateway_UpdateRestAPI(t *testing.T) {
	client := executeAPIClient(t)
	ctx := t.Context()
	api := createRestAPI(t, client, "apigw-update")

	if _, err := client.UpdateRestApi(ctx, &apigateway.UpdateRestApiInput{
		RestApiId: api.Id,
		PatchOperations: []types.PatchOperation{
			replaceOp("/name", "renamed"), replaceOp("/description", ""),
			replaceOp("/endpointConfiguration/types/EDGE", "REGIONAL"),
		},
	}); err != nil {
		t.Fatalf("UpdateRestApi: %v", err)
	}

	_, err := client.UpdateRestApi(ctx, &apigateway.UpdateRestApiInput{
		RestApiId: api.Id,
		PatchOperations: []types.PatchOperation{
			replaceOp("/name", "half"), replaceOp("/binaryMediaTypes", "image/png"),
		},
	})
	requireAPIError(t, err, "BadRequestException")

	got, err := client.GetRestApi(ctx, &apigateway.GetRestApiInput{RestApiId: api.Id})
	if err != nil {
		t.Fatalf("GetRestApi: %v", err)
	}

	if aws.ToString(got.Name) != "renamed" || aws.ToString(got.Description) != "" ||
		got.EndpointConfiguration.Types[0] != types.EndpointTypeRegional ||
		aws.ToString(got.RootResourceId) != aws.ToString(api.RootResourceId) {
		t.Errorf("GetRestApi = name %q, description %q, types %v, root %q", aws.ToString(got.Name),
			aws.ToString(got.Description), got.EndpointConfiguration.Types, aws.ToString(got.RootResourceId))
	}
}

// Renaming or moving a resource moves the paths below it.
func TestAPIGateway_UpdateResource(t *testing.T) {
	client := executeAPIClient(t)
	ctx := t.Context()
	api := createRestAPI(t, client, "apigw-update-resource")
	root := rootResourceID(t, client, api.Id)
	users := childResource(t, client, api.Id, root, "users")
	id := childResource(t, client, api.Id, aws.ToString(users), "{id}")
	v2 := childResource(t, client, api.Id, root, "v2")

	if _, err := client.UpdateResource(ctx, &apigateway.UpdateResourceInput{
		RestApiId: api.Id, ResourceId: users,
		PatchOperations: []types.PatchOperation{
			replaceOp("/parentId", aws.ToString(v2)), replaceOp("/pathPart", "members"),
		},
	}); err != nil {
		t.Fatalf("UpdateResource: %v", err)
	}

	child, err := client.GetResource(ctx, &apigateway.GetResourceInput{RestApiId: api.Id, ResourceId: id})
	if err != nil {
		t.Fatalf("GetResource: %v", err)
	}

	if aws.ToString(child.Path) != "/v2/members/{id}" {
		t.Errorf("child path = %q, want /v2/members/{id}", aws.ToString(child.Path))
	}

	_, err = client.UpdateResource(ctx, &apigateway.UpdateResourceInput{
		RestApiId: api.Id, ResourceId: v2,
		PatchOperations: []types.PatchOperation{replaceOp("/parentId", aws.ToString(users))},
	})
	requireAPIError(t, err, "BadRequestException")
}

// A method and its integration can be changed and the integration removed.
func TestAPIGateway_UpdateMethodAndIntegration(t *testing.T) {
	client := executeAPIClient(t)
	ctx := t.Context()
	api := createRestAPI(t, client, "apigw-update-method")
	items := childResource(t, client, api.Id, rootResourceID(t, client, api.Id), "items")
	restRoute(t, client, api.Id, items, http.MethodGet, "apigw-update-fn")

	method, err := client.UpdateMethod(ctx, &apigateway.UpdateMethodInput{
		RestApiId: api.Id, ResourceId: items, HttpMethod: aws.String(http.MethodGet),
		PatchOperations: []types.PatchOperation{
			replaceOp("/apiKeyRequired", "true"),
			{Op: types.OpAdd, Path: aws.String("/requestParameters/method.request.querystring.q"), Value: aws.String("true")},
		},
	})
	if err != nil {
		t.Fatalf("UpdateMethod: %v", err)
	}

	if !aws.ToBool(method.ApiKeyRequired) || !method.RequestParameters["method.request.querystring.q"] {
		t.Errorf("UpdateMethod = apiKeyRequired %t, parameters %v",
			aws.ToBool(method.ApiKeyRequired), method.RequestParameters)
	}

	integration, err := client.UpdateIntegration(ctx, &apigateway.UpdateIntegrationInput{
		RestApiId: api.Id, ResourceId: items, HttpMethod: aws.String(http.MethodGet),
		PatchOperations: []types.PatchOperation{
			replaceOp("/timeoutInMillis", "1000"),
			{Op: types.OpAdd, Path: aws.String("/requestTemplates/application~1json"), Value: aws.String("{}")},
		},
	})
	if err != nil {
		t.Fatalf("UpdateIntegration: %v", err)
	}

	if integration.TimeoutInMillis != 1000 || integration.RequestTemplates["application/json"] != "{}" {
		t.Errorf("UpdateIntegration = timeout %d, templates %v",
			integration.TimeoutInMillis, integration.RequestTemplates)
	}

	if _, err := client.DeleteIntegration(ctx, &apigateway.DeleteIntegrationInput{
		RestApiId: api.Id, ResourceId: items, HttpMethod: aws.String(http.MethodGet),
	}); err != nil {
		t.Fatalf("DeleteIntegration: %v", err)
	}

	_, err = client.GetIntegration(ctx, &apigateway.GetIntegrationInput{
		RestApiId: api.Id, ResourceId: items, HttpMethod: aws.String(http.MethodGet),
	})
	requireAPIError(t, err, "NotFoundException")
}

// A stage takes variables, method settings and another deployment, which it
// then serves.
func TestAPIGateway_UpdateStage(t *testing.T) {
	client := executeAPIClient(t)
	ctx := t.Context()
	backend := echoTarget(t)
	api := createRestAPI(t, client, "apigw-update-stage")
	root := rootResourceID(t, client, api.Id)

	if _, err := client.PutMethod(ctx, &apigateway.PutMethodInput{
		RestApiId: api.Id, ResourceId: aws.String(root), HttpMethod: aws.String(http.MethodGet),
		AuthorizationType: aws.String("NONE"),
	}); err != nil {
		t.Fatalf("PutMethod: %v", err)
	}

	deploy := func(path string) *string {
		if _, err := client.PutIntegration(ctx, &apigateway.PutIntegrationInput{
			RestApiId: api.Id, ResourceId: aws.String(root), HttpMethod: aws.String(http.MethodGet),
			Type: types.IntegrationTypeHttpProxy, IntegrationHttpMethod: aws.String(http.MethodGet),
			Uri: aws.String(backend + path),
		}); err != nil {
			t.Fatalf("PutIntegration: %v", err)
		}

		out, err := client.CreateDeployment(ctx, &apigateway.CreateDeploymentInput{RestApiId: api.Id})
		if err != nil {
			t.Fatalf("CreateDeployment: %v", err)
		}

		return out.Id
	}
	first, second := deploy("/one"), deploy("/two")

	if _, err := client.CreateStage(ctx, &apigateway.CreateStageInput{
		RestApiId: api.Id, StageName: aws.String("dev"), DeploymentId: first,
		Variables: map[string]string{"drop": "x"},
	}); err != nil {
		t.Fatalf("CreateStage: %v", err)
	}

	stage, err := client.UpdateStage(ctx, &apigateway.UpdateStageInput{
		RestApiId: api.Id, StageName: aws.String("dev"),
		PatchOperations: []types.PatchOperation{
			replaceOp("/deploymentId", aws.ToString(second)), replaceOp("/variables/keep", "1"),
			{Op: types.OpRemove, Path: aws.String("/variables/drop")},
			replaceOp("/*/*/throttling/rateLimit", "5"),
		},
	})
	if err != nil {
		t.Fatalf("UpdateStage: %v", err)
	}

	settings := stage.MethodSettings["*/*"]
	if !maps.Equal(stage.Variables, map[string]string{"keep": "1"}) || settings.ThrottlingRateLimit != 5 {
		t.Errorf("UpdateStage = variables %v, settings %+v", stage.Variables, stage.MethodSettings)
	}

	requireReached(t, *api.Id, map[string]string{"/dev": "GET /two?"})

	_, err = client.UpdateStage(ctx, &apigateway.UpdateStageInput{
		RestApiId: api.Id, StageName: aws.String("dev"),
		PatchOperations: []types.PatchOperation{replaceOp("/deploymentId", "missing")},
	})
	requireAPIError(t, err, "BadRequestException")
}

// The description of a deployment and the TTL of an authorizer can be changed.
func TestAPIGateway_UpdateDeploymentAndAuthorizer(t *testing.T) {
	client := executeAPIClient(t)
	ctx := t.Context()
	api := createRestAPI(t, client, "apigw-update-authorizer")

	authorizer, err := client.CreateAuthorizer(ctx, &apigateway.CreateAuthorizerInput{
		RestApiId: api.Id, Name: aws.String("auth"), Type: types.AuthorizerTypeToken,
		AuthorizerUri: aws.String(lambdaAuthorizerURI("fn")), IdentitySource: aws.String("method.request.header.Auth"),
	})
	if err != nil {
		t.Fatalf("CreateAuthorizer: %v", err)
	}

	updated, err := client.UpdateAuthorizer(ctx, &apigateway.UpdateAuthorizerInput{
		RestApiId: api.Id, AuthorizerId: authorizer.Id,
		PatchOperations: []types.PatchOperation{replaceOp("/authorizerResultTtlInSeconds", "0")},
	})
	if err != nil {
		t.Fatalf("UpdateAuthorizer: %v", err)
	}

	if updated.AuthorizerResultTtlInSeconds == nil || *updated.AuthorizerResultTtlInSeconds != 0 {
		t.Errorf("TTL = %v, want 0", updated.AuthorizerResultTtlInSeconds)
	}

	items := childResource(t, client, api.Id, rootResourceID(t, client, api.Id), "items")
	restRoute(t, client, api.Id, items, http.MethodGet, "apigw-update-fn")

	deployment, err := client.CreateDeployment(ctx, &apigateway.CreateDeploymentInput{RestApiId: api.Id})
	if err != nil {
		t.Fatalf("CreateDeployment: %v", err)
	}

	described, err := client.UpdateDeployment(ctx, &apigateway.UpdateDeploymentInput{
		RestApiId: api.Id, DeploymentId: deployment.Id,
		PatchOperations: []types.PatchOperation{replaceOp("/description", "second")},
	})
	if err != nil {
		t.Fatalf("UpdateDeployment: %v", err)
	}

	if aws.ToString(described.Description) != "second" {
		t.Errorf("description = %q", aws.ToString(described.Description))
	}
}

// Tags can be added to and removed from a REST API and a stage.
func TestAPIGateway_Tags(t *testing.T) {
	client := executeAPIClient(t)
	ctx := t.Context()
	api := createRestAPI(t, client, "apigw-tags")
	arn := "arn:aws:apigateway:us-east-1::/restapis/" + aws.ToString(api.Id)

	if _, err := client.TagResource(ctx, &apigateway.TagResourceInput{
		ResourceArn: aws.String(arn), Tags: map[string]string{"a": "1", "b": "2"},
	}); err != nil {
		t.Fatalf("TagResource: %v", err)
	}

	if _, err := client.UntagResource(ctx, &apigateway.UntagResourceInput{
		ResourceArn: aws.String(arn), TagKeys: []string{"a"},
	}); err != nil {
		t.Fatalf("UntagResource: %v", err)
	}

	tags, err := client.GetTags(ctx, &apigateway.GetTagsInput{ResourceArn: aws.String(arn)})
	if err != nil {
		t.Fatalf("GetTags: %v", err)
	}

	got, err := client.GetRestApi(ctx, &apigateway.GetRestApiInput{RestApiId: api.Id})
	if err != nil {
		t.Fatalf("GetRestApi: %v", err)
	}

	want := map[string]string{"b": "2"}
	if !maps.Equal(tags.Tags, want) || !maps.Equal(got.Tags, want) {
		t.Errorf("tags = %v, on the API %v, want %v", tags.Tags, got.Tags, want)
	}

	_, err = client.GetTags(ctx, &apigateway.GetTagsInput{ResourceArn: aws.String(arn + "/stages/none")})
	requireAPIError(t, err, "NotFoundException")
}
