//go:build integration

package integration

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/apigatewayv2"
	"github.com/aws/aws-sdk-go-v2/service/apigatewayv2/types"
	"github.com/aws/smithy-go"
	"github.com/sivchari/golden"
)

// createHTTPAPI creates an HTTP API that is deleted when the test ends.
func createHTTPAPI(t *testing.T, client *apigatewayv2.Client, name string) *string {
	t.Helper()

	out, err := client.CreateApi(t.Context(), &apigatewayv2.CreateApiInput{
		Name: aws.String(name), ProtocolType: types.ProtocolTypeHttp,
	})
	if err != nil {
		t.Fatalf("CreateApi: %v", err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteApi(context.Background(), &apigatewayv2.DeleteApiInput{ApiId: out.ApiId})
	})

	return out.ApiId
}

// A list is read in pages of maxResults items, each from where the one before
// ended.
// https://docs.aws.amazon.com/apigatewayv2/latest/api-reference/apis-apiid-routes.html
func TestAPIGatewayV2_Paging(t *testing.T) {
	client := executeAPIV2Client(t)
	apiID := createHTTPAPI(t, client, "apigwv2-paging")

	for _, key := range []string{"GET /c", "GET /a", "GET /b"} {
		httpRoute(t, client, &apigatewayv2.CreateRouteInput{ApiId: apiID, RouteKey: aws.String(key)})
	}

	var (
		pages []string
		token *string
	)

	for {
		out, err := client.GetRoutes(t.Context(), &apigatewayv2.GetRoutesInput{
			ApiId: apiID, MaxResults: aws.String("2"), NextToken: token,
		})
		if err != nil {
			t.Fatalf("GetRoutes: %v", err)
		}

		keys := make([]string, 0, len(out.Items))
		for _, route := range out.Items {
			keys = append(keys, aws.ToString(route.RouteKey))
		}

		pages = append(pages, strings.Join(keys, ", "))

		if token = out.NextToken; token == nil || len(pages) > 2 {
			break
		}
	}

	if want := []string{"GET /a, GET /b", "GET /c"}; !slices.Equal(pages, want) {
		t.Errorf("pages = %q, want %q", pages, want)
	}
}

// What API Gateway refuses to make of an HTTP API.
func TestAPIGatewayV2_Refusals(t *testing.T) {
	client := executeAPIV2Client(t)
	ctx := t.Context()
	apiID := createHTTPAPI(t, client, "apigwv2-refusals")

	refused := func(what, code string, err error) {
		t.Helper()

		var apiErr smithy.APIError
		if !errors.As(err, &apiErr) || apiErr.ErrorCode() != code {
			t.Errorf("%s: %v, want a %s", what, err, code)
		}
	}

	route := func(key, target string) (*apigatewayv2.CreateRouteOutput, error) {
		return client.CreateRoute(ctx, &apigatewayv2.CreateRouteInput{
			ApiId: apiID, RouteKey: aws.String(key), Target: aws.String(target),
		})
	}
	deploy := func(stage string) (*apigatewayv2.CreateDeploymentOutput, error) {
		return client.CreateDeployment(ctx, &apigatewayv2.CreateDeploymentInput{
			ApiId: apiID, StageName: aws.String(stage),
		})
	}
	stage := func(name, deploymentID string) error {
		_, err := client.CreateStage(ctx, &apigatewayv2.CreateStageInput{
			ApiId: apiID, StageName: aws.String(name), DeploymentId: aws.String(deploymentID),
		})

		return err
	}

	_, err := client.CreateApi(ctx, &apigatewayv2.CreateApiInput{
		Name: aws.String("apigwv2-smtp"), ProtocolType: types.ProtocolType("SMTP"),
	})
	refused("an unknown protocol", "BadRequestException", err)

	_, err = deploy("dev")
	refused("deploying to a stage that does not exist", "NotFoundException", err)

	if err := stage("dev", ""); err != nil {
		t.Fatalf("CreateStage: %v", err)
	}

	refused("creating a stage twice", "ConflictException", stage("dev", ""))
	refused("a stage of an unknown deployment", "BadRequestException", stage("prod", "nosuchid"))

	_, err = deploy("dev")
	refused("deploying an API without routes", "BadRequestException", err)

	integration, err := client.CreateIntegration(ctx, &apigatewayv2.CreateIntegrationInput{
		ApiId: apiID, IntegrationType: types.IntegrationTypeHttpProxy, IntegrationMethod: aws.String("ANY"),
		IntegrationUri: aws.String("http://localhost:9/backend"),
	})
	if err != nil {
		t.Fatalf("CreateIntegration: %v", err)
	}

	target := "integrations/" + aws.ToString(integration.IntegrationId)
	if _, err := route("GET /items", target); err != nil {
		t.Fatalf("CreateRoute: %v", err)
	}

	_, err = route("GET /items", target)
	refused("a route key twice", "ConflictException", err)

	_, err = route("items", target)
	refused("a route key without a method", "BadRequestException", err)

	_, err = route("GET /other", "integrations/nosuchid")
	refused("a route to an unknown integration", "BadRequestException", err)

	_, err = client.DeleteIntegration(ctx, &apigatewayv2.DeleteIntegrationInput{
		ApiId: apiID, IntegrationId: integration.IntegrationId,
	})
	refused("deleting the integration of a route", "ConflictException", err)

	deployment, err := deploy("dev")
	if err != nil {
		t.Fatalf("CreateDeployment: %v", err)
	}

	_, err = client.DeleteDeployment(ctx, &apigatewayv2.DeleteDeploymentInput{
		ApiId: apiID, DeploymentId: deployment.DeploymentId,
	})
	refused("deleting the deployment of a stage", "BadRequestException", err)
}

// An HTTP API created with a target has the integration, the $default route and
// the $default stage to reach it.
// https://docs.aws.amazon.com/apigatewayv2/latest/api-reference/apis.html
func TestAPIGatewayV2_QuickCreate(t *testing.T) {
	client := executeAPIV2Client(t)

	create := func(input *apigatewayv2.CreateApiInput) (*apigatewayv2.CreateApiOutput, error) {
		input.Name, input.ProtocolType = aws.String("apigwv2-quick"), types.ProtocolTypeHttp

		out, err := client.CreateApi(t.Context(), input)
		if err == nil {
			t.Cleanup(func() {
				_, _ = client.DeleteApi(context.Background(), &apigatewayv2.DeleteApiInput{ApiId: out.ApiId})
			})
		}

		return out, err
	}

	if _, err := create(&apigatewayv2.CreateApiInput{RouteKey: aws.String("GET /a")}); err == nil {
		t.Error("CreateApi took a route key without a target")
	}

	byURL, err := create(&apigatewayv2.CreateApiInput{Target: aws.String(echoTarget(t) + "/quick")})
	if err != nil {
		t.Fatalf("CreateApi: %v", err)
	}

	if status, body := callDefaultStage(t, http.MethodPost, *byURL.ApiId, "/any/path"); body != "POST /quick?" {
		t.Errorf("URL target reached %q (%d), want %q", body, status, "POST /quick?")
	}

	fn := lambdaBackend(t, "apigwv2-quick", lambdaAnswer(`"quick"`))

	byFunction, err := create(&apigatewayv2.CreateApiInput{
		RouteKey: aws.String("GET /a"),
		Target:   aws.String("arn:aws:lambda:us-east-1:000000000000:function:" + fn),
	})
	if err != nil {
		t.Fatalf("CreateApi: %v", err)
	}

	if status, body := callDefaultStage(t, http.MethodGet, *byFunction.ApiId, "/a"); body != "quick" {
		t.Errorf("function target reached %q (%d), want %q", body, status, "quick")
	}
}

// An update changes what it names, to nothing and to false as well, and keeps
// what it leaves out.
func TestAPIGatewayV2_Patch(t *testing.T) {
	client := executeAPIV2Client(t)
	ctx := t.Context()
	apiID := createHTTPAPI(t, client, "apigwv2-patch")

	if _, err := client.CreateStage(ctx, &apigatewayv2.CreateStageInput{
		ApiId: apiID, StageName: aws.String("dev"), AutoDeploy: aws.Bool(true), Description: aws.String("development"),
	}); err != nil {
		t.Fatalf("CreateStage: %v", err)
	}

	stage := func(input apigatewayv2.UpdateStageInput) (bool, string) {
		input.ApiId, input.StageName = apiID, aws.String("dev")

		out, err := client.UpdateStage(ctx, &input)
		if err != nil {
			t.Fatalf("UpdateStage: %v", err)
		}

		return aws.ToBool(out.AutoDeploy), aws.ToString(out.Description)
	}

	if auto, description := stage(apigatewayv2.UpdateStageInput{
		StageVariables: map[string]string{"a": "1"},
	}); !auto || description != "development" {
		t.Errorf("after updating the variables: autoDeploy %t, description %q", auto, description)
	}

	if auto, description := stage(apigatewayv2.UpdateStageInput{
		AutoDeploy: aws.Bool(false), Description: aws.String(""),
	}); auto || description != "" {
		t.Errorf("after clearing: autoDeploy %t, description %q", auto, description)
	}

	route, err := client.CreateRoute(ctx, &apigatewayv2.CreateRouteInput{
		ApiId: apiID, RouteKey: aws.String("GET /a"), ApiKeyRequired: aws.Bool(true),
	})
	if err != nil {
		t.Fatalf("CreateRoute: %v", err)
	}

	updated, err := client.UpdateRoute(ctx, &apigatewayv2.UpdateRouteInput{
		ApiId: apiID, RouteId: route.RouteId, OperationName: aws.String("list"),
	})
	if err != nil {
		t.Fatalf("UpdateRoute: %v", err)
	}

	if !aws.ToBool(updated.ApiKeyRequired) {
		t.Error("UpdateRoute without apiKeyRequired cleared it")
	}
}

// A route without an authorization type is open and an integration without a
// connection type goes over the internet.
func TestAPIGatewayV2_Defaults(t *testing.T) {
	client := executeAPIV2Client(t)
	apiID := createHTTPAPI(t, client, "apigwv2-defaults")

	route, err := client.CreateRoute(t.Context(), &apigatewayv2.CreateRouteInput{
		ApiId: apiID, RouteKey: aws.String("GET /a"),
	})
	if err != nil {
		t.Fatalf("CreateRoute: %v", err)
	}

	if route.AuthorizationType != types.AuthorizationTypeNone {
		t.Errorf("authorizationType = %q, want NONE", route.AuthorizationType)
	}

	integration, err := client.CreateIntegration(t.Context(), &apigatewayv2.CreateIntegrationInput{
		ApiId: apiID, IntegrationType: types.IntegrationTypeHttpProxy,
		IntegrationUri: aws.String("http://localhost:1"), IntegrationMethod: aws.String(http.MethodGet),
	})
	if err != nil {
		t.Fatalf("CreateIntegration: %v", err)
	}

	if integration.ConnectionType != types.ConnectionTypeInternet {
		t.Errorf("connectionType = %q, want INTERNET", integration.ConnectionType)
	}
}

// requireHTTPNotFound fails the test unless err is API Gateway v2's
// NotFoundException.
func requireHTTPNotFound(t *testing.T, err error) {
	t.Helper()

	var notFound *types.NotFoundException
	if !errors.As(err, &notFound) {
		t.Errorf("error = %v, want a NotFoundException", err)
	}
}

// requireNames fails the test unless got holds exactly want, in any order.
func requireNames(t *testing.T, what string, got []string, want ...string) {
	t.Helper()

	slices.Sort(got)
	slices.Sort(want)

	if !slices.Equal(got, want) {
		t.Errorf("%s = %q, want %q", what, got, want)
	}
}

func TestAPIGatewayV2_APILifecycle(t *testing.T) {
	client := executeAPIV2Client(t)

	created, err := client.CreateApi(t.Context(), &apigatewayv2.CreateApiInput{
		Name: aws.String("apigwv2-lifecycle"), ProtocolType: types.ProtocolTypeHttp,
		Description: aws.String("first"), Version: aws.String("1"),
		CorsConfiguration: &types.Cors{AllowOrigins: []string{"http://localhost:3000"}},
	})
	if err != nil {
		t.Fatalf("CreateApi: %v", err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteApi(context.Background(), &apigatewayv2.DeleteApiInput{ApiId: created.ApiId})
	})

	other := createHTTPAPI(t, client, "apigwv2-lifecycle-other")
	input := &apigatewayv2.GetApiInput{ApiId: created.ApiId}

	// get reads the API back.
	get := func() *apigatewayv2.GetApiOutput {
		got, err := client.GetApi(t.Context(), input)
		if err != nil {
			t.Fatalf("GetApi: %v", err)
		}

		requireRecent(t, "CreatedDate", got.CreatedDate)

		// The endpoint reaches this server, not AWS.
		server, err := url.Parse(testEndpoint())
		if err != nil {
			t.Fatalf("test endpoint: %v", err)
		}

		want := "http://" + aws.ToString(created.ApiId) + ".execute-api.localhost:" + server.Port()
		if got := aws.ToString(got.ApiEndpoint); got != want {
			t.Errorf("ApiEndpoint = %q, want %q", got, want)
		}

		return got
	}

	gold := golden.New(t, golden.WithIgnoreFields("ApiId", "ApiEndpoint", "CreatedDate", "ResultMetadata"))
	gold.Assert(t.Name()+"_created", get())

	if _, err := client.UpdateApi(t.Context(), &apigatewayv2.UpdateApiInput{
		ApiId: created.ApiId, Description: aws.String("second"),
		CorsConfiguration: &types.Cors{AllowOrigins: []string{"http://localhost:4000"}},
	}); err != nil {
		t.Fatalf("UpdateApi: %v", err)
	}

	// What the update left out is kept.
	gold.Assert(t.Name()+"_updated", get())

	list, err := client.GetApis(t.Context(), &apigatewayv2.GetApisInput{})
	if err != nil {
		t.Fatalf("GetApis: %v", err)
	}

	var listed []string
	for _, api := range list.Items {
		listed = append(listed, aws.ToString(api.ApiId))
	}

	if !slices.Contains(listed, aws.ToString(created.ApiId)) || !slices.Contains(listed, aws.ToString(other)) {
		t.Errorf("GetApis = %q, want both APIs", listed)
	}

	if _, err := client.DeleteApi(t.Context(), &apigatewayv2.DeleteApiInput{ApiId: created.ApiId}); err != nil {
		t.Fatalf("DeleteApi: %v", err)
	}

	_, err = client.GetApi(t.Context(), input)
	requireHTTPNotFound(t, err)
}

func TestAPIGatewayV2_Routes(t *testing.T) {
	client := executeAPIV2Client(t)
	apiID := createHTTPAPI(t, client, "apigwv2-routes")
	target := httpIntegration(t, client, apiID, "unused")

	var ids []*string

	for _, key := range []string{"GET /pets", "POST /pets"} {
		out, err := client.CreateRoute(t.Context(), &apigatewayv2.CreateRouteInput{
			ApiId: apiID, RouteKey: aws.String(key), Target: aws.String(target),
		})
		if err != nil {
			t.Fatalf("CreateRoute: %v", err)
		}

		ids = append(ids, out.RouteId)
	}

	if _, err := client.UpdateRoute(t.Context(), &apigatewayv2.UpdateRouteInput{
		ApiId: apiID, RouteId: ids[0], RouteKey: aws.String("GET /cats"),
	}); err != nil {
		t.Fatalf("UpdateRoute: %v", err)
	}

	got, err := client.GetRoute(t.Context(), &apigatewayv2.GetRouteInput{ApiId: apiID, RouteId: ids[0]})
	if err != nil {
		t.Fatalf("GetRoute: %v", err)
	}

	golden.New(t, golden.WithIgnoreFields("RouteId", "Target", "ResultMetadata")).Assert(t.Name()+"_updated", got)

	if aws.ToString(got.Target) != target {
		t.Errorf("Target = %q, want %q", aws.ToString(got.Target), target)
	}

	keys := func() []string {
		out, err := client.GetRoutes(t.Context(), &apigatewayv2.GetRoutesInput{ApiId: apiID})
		if err != nil {
			t.Fatalf("GetRoutes: %v", err)
		}

		var keys []string
		for _, r := range out.Items {
			keys = append(keys, aws.ToString(r.RouteKey))
		}

		return keys
	}

	requireNames(t, "routes", keys(), "GET /cats", "POST /pets")

	if _, err := client.DeleteRoute(t.Context(), &apigatewayv2.DeleteRouteInput{
		ApiId: apiID, RouteId: ids[1],
	}); err != nil {
		t.Fatalf("DeleteRoute: %v", err)
	}

	requireNames(t, "routes", keys(), "GET /cats")

	_, err = client.GetRoute(t.Context(), &apigatewayv2.GetRouteInput{ApiId: apiID, RouteId: ids[1]})
	requireHTTPNotFound(t, err)
}

func TestAPIGatewayV2_Integrations(t *testing.T) {
	client := executeAPIV2Client(t)
	apiID := createHTTPAPI(t, client, "apigwv2-integrations")

	created, err := client.CreateIntegration(t.Context(), &apigatewayv2.CreateIntegrationInput{
		ApiId: apiID, IntegrationType: types.IntegrationTypeHttpProxy,
		IntegrationMethod: aws.String("GET"), IntegrationUri: aws.String("http://localhost:9/first"),
		PayloadFormatVersion: aws.String("1.0"), TimeoutInMillis: aws.Int32(1000),
		RequestParameters:  map[string]string{"append:header.a": "b"},
		ResponseParameters: map[string]map[string]string{"200": {"overwrite:statuscode": "201"}},
	})
	if err != nil {
		t.Fatalf("CreateIntegration: %v", err)
	}

	if _, err := client.UpdateIntegration(t.Context(), &apigatewayv2.UpdateIntegrationInput{
		ApiId: apiID, IntegrationId: created.IntegrationId, Description: aws.String("updated"),
	}); err != nil {
		t.Fatalf("UpdateIntegration: %v", err)
	}

	input := &apigatewayv2.GetIntegrationInput{ApiId: apiID, IntegrationId: created.IntegrationId}

	got, err := client.GetIntegration(t.Context(), input)
	if err != nil {
		t.Fatalf("GetIntegration: %v", err)
	}

	golden.New(t, golden.WithIgnoreFields("IntegrationId", "ResultMetadata")).Assert(t.Name()+"_updated", got)

	const second = "arn:aws:lambda:us-east-1:000000000000:function:second"

	if _, err := client.CreateIntegration(t.Context(), &apigatewayv2.CreateIntegrationInput{
		ApiId: apiID, IntegrationType: types.IntegrationTypeAwsProxy, IntegrationUri: aws.String(second),
	}); err != nil {
		t.Fatalf("CreateIntegration: %v", err)
	}

	uris := func() []string {
		out, err := client.GetIntegrations(t.Context(), &apigatewayv2.GetIntegrationsInput{ApiId: apiID})
		if err != nil {
			t.Fatalf("GetIntegrations: %v", err)
		}

		var uris []string
		for _, i := range out.Items {
			uris = append(uris, aws.ToString(i.IntegrationUri))
		}

		return uris
	}

	requireNames(t, "integrations", uris(), "http://localhost:9/first", second)

	if _, err := client.DeleteIntegration(t.Context(), &apigatewayv2.DeleteIntegrationInput{
		ApiId: apiID, IntegrationId: created.IntegrationId,
	}); err != nil {
		t.Fatalf("DeleteIntegration: %v", err)
	}

	requireNames(t, "integrations", uris(), second)

	_, err = client.GetIntegration(t.Context(), input)
	requireHTTPNotFound(t, err)
}

func TestAPIGatewayV2_Authorizers(t *testing.T) {
	client := executeAPIV2Client(t)
	apiID := createHTTPAPI(t, client, "apigwv2-authorizers")

	create := func(api *string, name string) (*apigatewayv2.CreateAuthorizerOutput, error) {
		return client.CreateAuthorizer(t.Context(), &apigatewayv2.CreateAuthorizerInput{
			ApiId: api, Name: aws.String(name), AuthorizerType: types.AuthorizerTypeJwt,
			IdentitySource: []string{"$request.header.Authorization"},
			JwtConfiguration: &types.JWTConfiguration{
				Audience: []string{"web"}, Issuer: aws.String("http://localhost/issuer"),
			},
		})
	}

	_, err := create(aws.String("nosuchapi"), "orphan")
	requireHTTPNotFound(t, err)

	created, err := create(apiID, "first")
	if err != nil {
		t.Fatalf("CreateAuthorizer: %v", err)
	}

	if _, err := client.UpdateAuthorizer(t.Context(), &apigatewayv2.UpdateAuthorizerInput{
		ApiId: apiID, AuthorizerId: created.AuthorizerId, Name: aws.String("renamed"),
	}); err != nil {
		t.Fatalf("UpdateAuthorizer: %v", err)
	}

	input := &apigatewayv2.GetAuthorizerInput{ApiId: apiID, AuthorizerId: created.AuthorizerId}

	got, err := client.GetAuthorizer(t.Context(), input)
	if err != nil {
		t.Fatalf("GetAuthorizer: %v", err)
	}

	golden.New(t, golden.WithIgnoreFields("AuthorizerId", "ResultMetadata")).Assert(t.Name()+"_renamed", got)

	if _, err := create(apiID, "second"); err != nil {
		t.Fatalf("CreateAuthorizer: %v", err)
	}

	names := func() []string {
		out, err := client.GetAuthorizers(t.Context(), &apigatewayv2.GetAuthorizersInput{ApiId: apiID})
		if err != nil {
			t.Fatalf("GetAuthorizers: %v", err)
		}

		var names []string
		for _, a := range out.Items {
			names = append(names, aws.ToString(a.Name))
		}

		return names
	}

	requireNames(t, "authorizers", names(), "renamed", "second")

	if _, err := client.DeleteAuthorizer(t.Context(), &apigatewayv2.DeleteAuthorizerInput{
		ApiId: apiID, AuthorizerId: created.AuthorizerId,
	}); err != nil {
		t.Fatalf("DeleteAuthorizer: %v", err)
	}

	requireNames(t, "authorizers", names(), "second")

	_, err = client.GetAuthorizer(t.Context(), input)
	requireHTTPNotFound(t, err)
}

// httpStageNames returns the names of the API's stages.
func httpStageNames(t *testing.T, client *apigatewayv2.Client, apiID *string) []string {
	t.Helper()

	out, err := client.GetStages(t.Context(), &apigatewayv2.GetStagesInput{ApiId: apiID})
	if err != nil {
		t.Fatalf("GetStages: %v", err)
	}

	var names []string
	for _, s := range out.Items {
		names = append(names, aws.ToString(s.StageName))
	}

	return names
}

func TestAPIGatewayV2_Stages(t *testing.T) {
	client := executeAPIV2Client(t)
	apiID := createHTTPAPI(t, client, "apigwv2-stages")

	create := &apigatewayv2.CreateStageInput{
		ApiId: apiID, StageName: aws.String("dev"), AutoDeploy: aws.Bool(true),
		Description: aws.String("development"), StageVariables: map[string]string{"env": "dev"},
	}

	if _, err := client.CreateStage(t.Context(), create); err != nil {
		t.Fatalf("CreateStage: %v", err)
	}

	var conflict *types.ConflictException
	if _, err := client.CreateStage(t.Context(), create); !errors.As(err, &conflict) {
		t.Errorf("creating the stage again: %v, want a ConflictException", err)
	}

	if _, err := client.UpdateStage(t.Context(), &apigatewayv2.UpdateStageInput{
		ApiId: apiID, StageName: aws.String("dev"), AutoDeploy: aws.Bool(true),
		StageVariables: map[string]string{"env": "test"},
	}); err != nil {
		t.Fatalf("UpdateStage: %v", err)
	}

	input := &apigatewayv2.GetStageInput{ApiId: apiID, StageName: aws.String("dev")}

	got, err := client.GetStage(t.Context(), input)
	if err != nil {
		t.Fatalf("GetStage: %v", err)
	}

	requireRecent(t, "LastUpdatedDate", got.LastUpdatedDate)
	golden.New(t, golden.WithIgnoreFields("CreatedDate", "LastUpdatedDate", "ResultMetadata")).
		Assert(t.Name()+"_updated", got)

	if _, err := client.CreateStage(t.Context(), &apigatewayv2.CreateStageInput{
		ApiId: apiID, StageName: aws.String("prod"),
	}); err != nil {
		t.Fatalf("CreateStage: %v", err)
	}

	requireNames(t, "stages", httpStageNames(t, client, apiID), "dev", "prod")

	if _, err := client.DeleteStage(t.Context(), &apigatewayv2.DeleteStageInput{
		ApiId: apiID, StageName: aws.String("dev"),
	}); err != nil {
		t.Fatalf("DeleteStage: %v", err)
	}

	requireNames(t, "stages", httpStageNames(t, client, apiID), "prod")

	_, err = client.GetStage(t.Context(), input)
	requireHTTPNotFound(t, err)
}

func TestAPIGatewayV2_Deployments(t *testing.T) {
	client := executeAPIV2Client(t)
	apiID := createHTTPAPI(t, client, "apigwv2-deployments")

	// An API without a route cannot be deployed.
	httpRoute(t, client, &apigatewayv2.CreateRouteInput{
		ApiId: apiID, RouteKey: aws.String("GET /"), Target: aws.String(httpIntegration(t, client, apiID, "unused")),
	})

	if _, err := client.CreateStage(t.Context(), &apigatewayv2.CreateStageInput{
		ApiId: apiID, StageName: aws.String("dev"),
	}); err != nil {
		t.Fatalf("CreateStage: %v", err)
	}

	first, err := client.CreateDeployment(t.Context(), &apigatewayv2.CreateDeploymentInput{
		ApiId: apiID, StageName: aws.String("dev"), Description: aws.String("first"),
	})
	if err != nil {
		t.Fatalf("CreateDeployment: %v", err)
	}

	stage, err := client.GetStage(t.Context(), &apigatewayv2.GetStageInput{ApiId: apiID, StageName: aws.String("dev")})
	if err != nil {
		t.Fatalf("GetStage: %v", err)
	}

	if aws.ToString(stage.DeploymentId) != aws.ToString(first.DeploymentId) {
		t.Errorf("stage deployment = %q, want %q", aws.ToString(stage.DeploymentId), aws.ToString(first.DeploymentId))
	}

	input := &apigatewayv2.GetDeploymentInput{ApiId: apiID, DeploymentId: first.DeploymentId}

	got, err := client.GetDeployment(t.Context(), input)
	if err != nil {
		t.Fatalf("GetDeployment: %v", err)
	}

	golden.New(t, golden.WithIgnoreFields("DeploymentId", "CreatedDate", "ResultMetadata")).Assert(t.Name()+"_get", got)

	second, err := client.CreateDeployment(t.Context(), &apigatewayv2.CreateDeploymentInput{ApiId: apiID})
	if err != nil {
		t.Fatalf("CreateDeployment: %v", err)
	}

	ids := func() []string {
		out, err := client.GetDeployments(t.Context(), &apigatewayv2.GetDeploymentsInput{ApiId: apiID})
		if err != nil {
			t.Fatalf("GetDeployments: %v", err)
		}

		var ids []string
		for _, d := range out.Items {
			ids = append(ids, aws.ToString(d.DeploymentId))
		}

		return ids
	}

	requireNames(t, "deployments", ids(), aws.ToString(first.DeploymentId), aws.ToString(second.DeploymentId))

	// No stage serves the second deployment.
	if _, err := client.DeleteDeployment(t.Context(), &apigatewayv2.DeleteDeploymentInput{
		ApiId: apiID, DeploymentId: second.DeploymentId,
	}); err != nil {
		t.Fatalf("DeleteDeployment: %v", err)
	}

	requireNames(t, "deployments", ids(), aws.ToString(first.DeploymentId))
}

func TestAPIGatewayV2_Tags(t *testing.T) {
	client := executeAPIV2Client(t)

	api, err := client.CreateApi(t.Context(), &apigatewayv2.CreateApiInput{
		Name: aws.String("apigwv2-tags"), ProtocolType: types.ProtocolTypeHttp,
		Tags: map[string]string{"env": "test"},
	})
	if err != nil {
		t.Fatalf("CreateApi: %v", err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteApi(context.Background(), &apigatewayv2.DeleteApiInput{ApiId: api.ApiId})
	})

	if _, err := client.CreateStage(t.Context(), &apigatewayv2.CreateStageInput{
		ApiId: api.ApiId, StageName: aws.String("dev"),
	}); err != nil {
		t.Fatalf("CreateStage: %v", err)
	}

	apiARN := aws.String("arn:aws:apigateway:us-east-1::/apis/" + aws.ToString(api.ApiId))
	stageARN := aws.String(aws.ToString(apiARN) + "/stages/dev")

	for arn, tags := range map[*string]map[string]string{
		apiARN:   {"team": "a", "owner": "b"},
		stageARN: {"stage": "dev"},
	} {
		if _, err := client.TagResource(t.Context(), &apigatewayv2.TagResourceInput{
			ResourceArn: arn, Tags: tags,
		}); err != nil {
			t.Fatalf("TagResource: %v", err)
		}
	}

	if _, err := client.UntagResource(t.Context(), &apigatewayv2.UntagResourceInput{
		ResourceArn: apiARN, TagKeys: []string{"owner"},
	}); err != nil {
		t.Fatalf("UntagResource: %v", err)
	}

	// The tag given at creation survives tagging and untagging others.
	for arn, want := range map[*string]map[string]string{
		apiARN:   {"env": "test", "team": "a"},
		stageARN: {"stage": "dev"},
	} {
		got, err := client.GetTags(t.Context(), &apigatewayv2.GetTagsInput{ResourceArn: arn})
		if err != nil {
			t.Fatalf("GetTags: %v", err)
		}

		if !maps.Equal(got.Tags, want) {
			t.Errorf("tags of %s = %v, want %v", aws.ToString(arn), got.Tags, want)
		}
	}
}
