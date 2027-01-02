//go:build integration

package integration

import (
	"net/http"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/apigateway"
	"github.com/aws/aws-sdk-go-v2/service/apigateway/types"
	"github.com/aws/aws-sdk-go-v2/service/apigatewayv2"
	v2types "github.com/aws/aws-sdk-go-v2/service/apigatewayv2/types"
)

// requireReached fails the test unless a GET of each target answers 200 with
// what echoTarget received.
func requireReached(t *testing.T, apiID string, want map[string]string) {
	t.Helper()

	for target, reached := range want {
		resp, body := invokeAPI(t, http.MethodGet, apiID, target, "", nil)
		if resp.StatusCode != http.StatusOK || body != reached {
			t.Errorf("%s = %d %q, want %q", target, resp.StatusCode, body, reached)
		}
	}
}

// A stage serves the resources, methods and integrations its deployment was
// made from, until the API is deployed to it again.
// https://docs.aws.amazon.com/apigateway/latest/developerguide/how-to-deploy-api.html
func TestExecuteAPI_DeploymentSnapshot(t *testing.T) {
	client := executeAPIClient(t)
	ctx := t.Context()
	backend := echoTarget(t)
	api := createRestAPI(t, client, "exec-snapshot")
	root := rootResourceID(t, client, api.Id)

	addMethod := func(pathPart string) *string {
		resource := childResource(t, client, api.Id, root, pathPart)

		if _, err := client.PutMethod(ctx, &apigateway.PutMethodInput{
			RestApiId: api.Id, ResourceId: resource, HttpMethod: aws.String(http.MethodGet),
			AuthorizationType: aws.String("NONE"),
		}); err != nil {
			t.Fatalf("PutMethod: %v", err)
		}

		return resource
	}
	integrate := func(resource *string, path string) {
		if _, err := client.PutIntegration(ctx, &apigateway.PutIntegrationInput{
			RestApiId: api.Id, ResourceId: resource, HttpMethod: aws.String(http.MethodGet),
			Type: types.IntegrationTypeHttpProxy, IntegrationHttpMethod: aws.String(http.MethodGet),
			Uri: aws.String(backend + path),
		}); err != nil {
			t.Fatalf("PutIntegration: %v", err)
		}
	}
	deploy := func(stage string) *string {
		out, err := client.CreateDeployment(ctx, &apigateway.CreateDeploymentInput{
			RestApiId: api.Id, StageName: aws.String(stage),
		})
		if err != nil {
			t.Fatalf("CreateDeployment: %v", err)
		}

		return out.Id
	}

	items := addMethod("items")
	integrate(items, "/one")
	first := deploy("dev")

	integrate(items, "/two")
	integrate(addMethod("more"), "/more")

	requireReached(t, *api.Id, map[string]string{"/dev/items": "GET /one?"})

	if status, body := callStage(t, http.MethodGet, *api.Id, "dev", "/more"); status != http.StatusForbidden {
		t.Errorf("/dev/more before redeploying = %d %s, want 403", status, body)
	}

	deploy("dev")

	if _, err := client.CreateStage(ctx, &apigateway.CreateStageInput{
		RestApiId: api.Id, StageName: aws.String("old"), DeploymentId: first,
	}); err != nil {
		t.Fatalf("CreateStage: %v", err)
	}

	requireReached(t, *api.Id, map[string]string{
		"/dev/items": "GET /two?", "/dev/more": "GET /more?", "/old/items": "GET /one?",
	})
}

// An HTTP API stage serves its deployment too, unless it deploys changes by
// itself. Turning that off leaves the stage with the API as it was then.
// https://docs.aws.amazon.com/apigateway/latest/developerguide/http-api-stages.html
func TestExecuteAPIV2_DeploymentSnapshot(t *testing.T) {
	client := executeAPIV2Client(t)
	ctx := t.Context()
	backend := echoTarget(t)
	apiID := createHTTPAPI(t, client, "exec-v2-snapshot")

	integration, err := client.CreateIntegration(ctx, &apigatewayv2.CreateIntegrationInput{
		ApiId: apiID, IntegrationType: v2types.IntegrationTypeHttpProxy,
		IntegrationMethod: aws.String(http.MethodGet), IntegrationUri: aws.String(backend + "/one"),
	})
	if err != nil {
		t.Fatalf("CreateIntegration: %v", err)
	}

	target := aws.String("integrations/" + aws.ToString(integration.IntegrationId))
	addRoute := func(routeKey string) {
		httpRoute(t, client, &apigatewayv2.CreateRouteInput{
			ApiId: apiID, RouteKey: aws.String(routeKey), Target: target,
		})
	}
	integrate := func(path string) {
		if _, err := client.UpdateIntegration(ctx, &apigatewayv2.UpdateIntegrationInput{
			ApiId: apiID, IntegrationId: integration.IntegrationId, IntegrationUri: aws.String(backend + path),
		}); err != nil {
			t.Fatalf("UpdateIntegration: %v", err)
		}
	}
	deploy := func(stage string) {
		if _, err := client.CreateDeployment(ctx, &apigatewayv2.CreateDeploymentInput{
			ApiId: apiID, StageName: aws.String(stage),
		}); err != nil {
			t.Fatalf("CreateDeployment: %v", err)
		}
	}

	addRoute("GET /items")
	httpStage(t, client, apiID, "live", nil)

	if _, err := client.CreateStage(ctx, &apigatewayv2.CreateStageInput{
		ApiId: apiID, StageName: aws.String("dev"),
	}); err != nil {
		t.Fatalf("CreateStage: %v", err)
	}

	deploy("dev")
	integrate("/two")
	addRoute("GET /more")

	requireReached(t, *apiID, map[string]string{
		"/dev/items": "GET /one?", "/live/items": "GET /two?", "/live/more": "GET /two?",
	})

	if status, body := callStage(t, http.MethodGet, *apiID, "dev", "/more"); status != http.StatusNotFound {
		t.Errorf("/dev/more before redeploying = %d %s, want 404", status, body)
	}

	if _, err := client.UpdateStage(ctx, &apigatewayv2.UpdateStageInput{
		ApiId: apiID, StageName: aws.String("live"), AutoDeploy: aws.Bool(false),
	}); err != nil {
		t.Fatalf("UpdateStage: %v", err)
	}

	integrate("/three")
	deploy("dev")

	requireReached(t, *apiID, map[string]string{
		"/dev/items": "GET /three?", "/dev/more": "GET /three?", "/live/items": "GET /two?",
	})
}
