//go:build integration

package integration

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	"github.com/aws/aws-sdk-go-v2/service/apigateway"
	"github.com/aws/aws-sdk-go-v2/service/apigateway/types"
	"github.com/aws/smithy-go"
	"github.com/sivchari/golden"
)

// createRestAPI creates a REST API that is deleted when the test ends.
func createRestAPI(t *testing.T, client *apigateway.Client, name string) *apigateway.CreateRestApiOutput {
	t.Helper()

	out, err := client.CreateRestApi(t.Context(), &apigateway.CreateRestApiInput{
		Name:        aws.String(name),
		Description: aws.String("REST API of " + name),
	})
	if err != nil {
		t.Fatalf("CreateRestApi: %v", err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteRestApi(context.Background(), &apigateway.DeleteRestApiInput{RestApiId: out.Id})
	})

	return out
}

// What a request leaves out reads back with the value API Gateway gives it.
func TestAPIGateway_Defaults(t *testing.T) {
	client := executeAPIClient(t)
	ctx := t.Context()
	api := createRestAPI(t, client, "apigw-defaults")

	got, err := client.GetRestApi(ctx, &apigateway.GetRestApiInput{RestApiId: api.Id})
	if err != nil {
		t.Fatalf("GetRestApi: %v", err)
	}

	if got.ApiKeySource != types.ApiKeySourceTypeHeader {
		t.Errorf("apiKeySource = %q, want HEADER", got.ApiKeySource)
	}

	if got.EndpointConfiguration == nil ||
		!slices.Equal(got.EndpointConfiguration.Types, []types.EndpointType{types.EndpointTypeEdge}) {
		t.Errorf("endpointConfiguration = %+v, want EDGE", got.EndpointConfiguration)
	}

	items := childResource(t, client, api.Id, rootResourceID(t, client, api.Id), "items")
	restRoute(t, client, api.Id, items, http.MethodGet, "apigw-defaults-fn")

	integration, err := client.GetIntegration(ctx, &apigateway.GetIntegrationInput{
		RestApiId: api.Id, ResourceId: items, HttpMethod: aws.String(http.MethodGet),
	})
	if err != nil {
		t.Fatalf("GetIntegration: %v", err)
	}

	if integration.ConnectionType != types.ConnectionTypeInternet {
		t.Errorf("connectionType = %q, want INTERNET", integration.ConnectionType)
	}
}

// requireNotFound fails the test unless err is API Gateway's 404.
func requireNotFound(t *testing.T, err error) {
	t.Helper()

	var notFound *types.NotFoundException

	var response *awshttp.ResponseError

	if !errors.As(err, &notFound) || !errors.As(err, &response) || response.HTTPStatusCode() != http.StatusNotFound {
		t.Errorf("error = %v, want a NotFoundException with status 404", err)
	}
}

// requireRecent fails the test unless got is about now.
func requireRecent(t *testing.T, field string, got *time.Time) {
	t.Helper()

	if got == nil || time.Since(*got).Abs() > time.Hour {
		t.Errorf("%s = %v, want about now", field, got)
	}
}

func TestAPIGateway_RestAPILifecycle(t *testing.T) {
	client := executeAPIClient(t)
	first := createRestAPI(t, client, "apigw-lifecycle")
	second := createRestAPI(t, client, "apigw-lifecycle-other")

	got, err := client.GetRestApi(t.Context(), &apigateway.GetRestApiInput{RestApiId: first.Id})
	if err != nil {
		t.Fatalf("GetRestApi: %v", err)
	}

	golden.New(t, golden.WithIgnoreFields("Id", "CreatedDate", "RootResourceId", "ResultMetadata")).
		Assert(t.Name()+"_get", got)
	requireRecent(t, "CreatedDate", got.CreatedDate)

	if root := rootResourceID(t, client, first.Id); aws.ToString(got.RootResourceId) != root {
		t.Errorf("RootResourceId = %q, want %q", aws.ToString(got.RootResourceId), root)
	}

	list, err := client.GetRestApis(t.Context(), &apigateway.GetRestApisInput{})
	if err != nil {
		t.Fatalf("GetRestApis: %v", err)
	}

	var listed []string
	for _, api := range list.Items {
		listed = append(listed, aws.ToString(api.Id))
	}

	if !slices.Contains(listed, aws.ToString(first.Id)) || !slices.Contains(listed, aws.ToString(second.Id)) {
		t.Errorf("GetRestApis = %q, want both APIs", listed)
	}

	if _, err := client.DeleteRestApi(t.Context(), &apigateway.DeleteRestApiInput{RestApiId: first.Id}); err != nil {
		t.Fatalf("DeleteRestApi: %v", err)
	}

	_, err = client.GetRestApi(t.Context(), &apigateway.GetRestApiInput{RestApiId: first.Id})
	requireNotFound(t, err)
}

// resourceParents returns, for each resource path of the API, the path of its
// parent.
func resourceParents(t *testing.T, client *apigateway.Client, apiID *string) map[string]string {
	t.Helper()

	out, err := client.GetResources(t.Context(), &apigateway.GetResourcesInput{RestApiId: apiID})
	if err != nil {
		t.Fatalf("GetResources: %v", err)
	}

	paths := map[string]string{}
	for _, r := range out.Items {
		paths[aws.ToString(r.Id)] = aws.ToString(r.Path)
	}

	parents := map[string]string{}
	for _, r := range out.Items {
		parents[aws.ToString(r.Path)] = paths[aws.ToString(r.ParentId)]
	}

	return parents
}

func TestAPIGateway_Resources(t *testing.T) {
	client := executeAPIClient(t)
	api := createRestAPI(t, client, "apigw-resources")
	root := rootResourceID(t, client, api.Id)

	create := func(parent, pathPart string) (*apigateway.CreateResourceOutput, error) {
		return client.CreateResource(t.Context(), &apigateway.CreateResourceInput{
			RestApiId: api.Id, ParentId: aws.String(parent), PathPart: aws.String(pathPart),
		})
	}

	users, err := create(root, "users")
	if err != nil {
		t.Fatalf("CreateResource: %v", err)
	}

	user, err := create(aws.ToString(users.Id), "{id}")
	if err != nil {
		t.Fatalf("CreateResource: %v", err)
	}

	got, err := client.GetResource(t.Context(), &apigateway.GetResourceInput{RestApiId: api.Id, ResourceId: user.Id})
	if err != nil {
		t.Fatalf("GetResource: %v", err)
	}

	golden.New(t, golden.WithIgnoreFields("Id", "ParentId", "ResultMetadata")).Assert(t.Name()+"_get", got)

	want := map[string]string{"/": "", "/users": "/", "/users/{id}": "/users"}
	if parents := resourceParents(t, client, api.Id); !maps.Equal(parents, want) {
		t.Errorf("resources and their parents = %v, want %v", parents, want)
	}

	_, err = create("nosuchid", "orphan")
	requireNotFound(t, err)

	var badRequest *types.BadRequestException

	_, err = client.DeleteResource(t.Context(), &apigateway.DeleteResourceInput{
		RestApiId: api.Id, ResourceId: aws.String(root),
	})
	if !errors.As(err, &badRequest) {
		t.Errorf("deleting the root resource: %v, want a BadRequestException", err)
	}

	if _, err := client.DeleteResource(t.Context(), &apigateway.DeleteResourceInput{
		RestApiId: api.Id, ResourceId: user.Id,
	}); err != nil {
		t.Fatalf("DeleteResource: %v", err)
	}

	_, err = client.GetResource(t.Context(), &apigateway.GetResourceInput{RestApiId: api.Id, ResourceId: user.Id})
	requireNotFound(t, err)
}

func TestAPIGateway_MethodsAndIntegrations(t *testing.T) {
	client := executeAPIClient(t)
	api := createRestAPI(t, client, "apigw-methods")
	root := aws.String(rootResourceID(t, client, api.Id))
	verb := aws.String(http.MethodGet)

	if _, err := client.PutMethod(t.Context(), &apigateway.PutMethodInput{
		RestApiId: api.Id, ResourceId: root, HttpMethod: verb,
		AuthorizationType: aws.String("AWS_IAM"), ApiKeyRequired: true, OperationName: aws.String("list"),
	}); err != nil {
		t.Fatalf("PutMethod: %v", err)
	}

	integrationInput := &apigateway.GetIntegrationInput{RestApiId: api.Id, ResourceId: root, HttpMethod: verb}

	_, err := client.GetIntegration(t.Context(), integrationInput)
	requireNotFound(t, err)

	if _, err := client.PutIntegration(t.Context(), &apigateway.PutIntegrationInput{
		RestApiId: api.Id, ResourceId: root, HttpMethod: verb,
		Type:                  types.IntegrationTypeHttpProxy,
		IntegrationHttpMethod: aws.String(http.MethodPost),
		Uri:                   aws.String("http://localhost:9/backend"),
		ConnectionType:        types.ConnectionTypeVpcLink,
		ConnectionId:          aws.String("link"),
		PassthroughBehavior:   aws.String("NEVER"),
		ContentHandling:       types.ContentHandlingStrategyConvertToText,
		TimeoutInMillis:       aws.Int32(1000),
		CacheNamespace:        aws.String("namespace"),
		CacheKeyParameters:    []string{"method.request.header.A"},
		RequestParameters:     map[string]string{"integration.request.header.A": "method.request.header.A"},
		RequestTemplates:      map[string]string{"application/json": "{}"},
	}); err != nil {
		t.Fatalf("PutIntegration: %v", err)
	}

	integration, err := client.GetIntegration(t.Context(), integrationInput)
	if err != nil {
		t.Fatalf("GetIntegration: %v", err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_integration", integration)

	methodInput := &apigateway.GetMethodInput{RestApiId: api.Id, ResourceId: root, HttpMethod: verb}

	method, err := client.GetMethod(t.Context(), methodInput)
	if err != nil {
		t.Fatalf("GetMethod: %v", err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_method", method)

	if _, err := client.DeleteMethod(t.Context(), &apigateway.DeleteMethodInput{
		RestApiId: api.Id, ResourceId: root, HttpMethod: verb,
	}); err != nil {
		t.Fatalf("DeleteMethod: %v", err)
	}

	_, err = client.GetMethod(t.Context(), methodInput)
	requireNotFound(t, err)
}

// Deploying to a stage that exists moves the stage to the new deployment and
// keeps the rest of it; variables given replace those of the stage.
// https://docs.aws.amazon.com/apigateway/latest/api/API_CreateDeployment.html
func TestAPIGateway_Redeploy(t *testing.T) {
	client := executeAPIClient(t)
	api := createRestAPI(t, client, "apigw-redeploy")
	restRoute(t, client, api.Id, aws.String(rootResourceID(t, client, api.Id)), http.MethodGet, "unused")

	deploy := func(input apigateway.CreateDeploymentInput) (string, *apigateway.GetStageOutput) {
		input.RestApiId, input.StageName = api.Id, aws.String("dev")

		d, err := client.CreateDeployment(t.Context(), &input)
		if err != nil {
			t.Fatalf("CreateDeployment: %v", err)
		}

		stage, err := client.GetStage(t.Context(), &apigateway.GetStageInput{
			RestApiId: api.Id, StageName: aws.String("dev"),
		})
		if err != nil {
			t.Fatalf("GetStage: %v", err)
		}

		return aws.ToString(d.Id), stage
	}

	_, created := deploy(apigateway.CreateDeploymentInput{
		StageDescription: aws.String("development"), Variables: map[string]string{"a": "1"},
	})
	if got := aws.ToString(created.Description); got != "development" || created.Variables["a"] != "1" {
		t.Errorf("new stage has description %q and variables %v", got, created.Variables)
	}

	second, kept := deploy(apigateway.CreateDeploymentInput{StageDescription: aws.String("ignored")})
	if aws.ToString(kept.DeploymentId) != second || aws.ToString(kept.Description) != "development" ||
		!maps.Equal(kept.Variables, map[string]string{"a": "1"}) || !kept.CreatedDate.Equal(*created.CreatedDate) {
		t.Errorf("redeployed stage = %q %q %v %v, want %q and what it had",
			aws.ToString(kept.DeploymentId), aws.ToString(kept.Description), kept.Variables, kept.CreatedDate, second)
	}

	_, replaced := deploy(apigateway.CreateDeploymentInput{Variables: map[string]string{"b": "2"}})
	if !maps.Equal(replaced.Variables, map[string]string{"b": "2"}) {
		t.Errorf("variables = %v, want only b", replaced.Variables)
	}
}

// A list is read in pages of limit items, 25 unless the request says, each from
// where the one before ended.
// https://docs.aws.amazon.com/apigateway/latest/api/API_GetResources.html
func TestAPIGateway_Paging(t *testing.T) {
	client := executeAPIClient(t)
	api := createRestAPI(t, client, "apigw-paging")
	root := rootResourceID(t, client, api.Id)

	want := []string{"/"}

	for i := range 26 {
		part := fmt.Sprintf("r%02d", i)
		childResource(t, client, api.Id, root, part)

		want = append(want, "/"+part)
	}

	first, err := client.GetResources(t.Context(), &apigateway.GetResourcesInput{RestApiId: api.Id})
	if err != nil || len(first.Items) != 25 || first.Position == nil {
		t.Fatalf("first page = %d resources, position %v, %v; want 25 and one", len(first.Items), first.Position, err)
	}

	var (
		got   []string
		sizes []int
	)

	pages := apigateway.NewGetResourcesPaginator(client, &apigateway.GetResourcesInput{
		RestApiId: api.Id, Limit: aws.Int32(10),
	})
	for pages.HasMorePages() {
		page, err := pages.NextPage(t.Context())
		if err != nil {
			t.Fatalf("GetResources: %v", err)
		}

		sizes = append(sizes, len(page.Items))

		for _, resource := range page.Items {
			got = append(got, aws.ToString(resource.Path))
		}
	}

	if !slices.Equal(got, want) || !slices.Equal(sizes, []int{10, 10, 7}) {
		t.Errorf("pages of %v hold %q, want 10, 10 and 7 of %q", sizes, got, want)
	}

	var badRequest *types.BadRequestException

	_, err = client.GetResources(t.Context(), &apigateway.GetResourcesInput{
		RestApiId: api.Id, Position: aws.String("not a position"),
	})
	if !errors.As(err, &badRequest) {
		t.Errorf("a position nobody gave: %v, want a BadRequestException", err)
	}
}

// What API Gateway refuses to make of a REST API.
func TestAPIGateway_Refusals(t *testing.T) {
	client := executeAPIClient(t)
	ctx := t.Context()
	api := createRestAPI(t, client, "apigw-refusals")
	root := aws.String(rootResourceID(t, client, api.Id))
	verb := aws.String(http.MethodGet)

	refused := func(what, code string, err error) {
		t.Helper()

		var apiErr smithy.APIError
		if !errors.As(err, &apiErr) || apiErr.ErrorCode() != code {
			t.Errorf("%s: %v, want a %s", what, err, code)
		}
	}

	resource := func(parent *string, part string) error {
		_, err := client.CreateResource(ctx, &apigateway.CreateResourceInput{
			RestApiId: api.Id, ParentId: parent, PathPart: aws.String(part),
		})

		return err
	}
	method := func(verb, authorizationType string) error {
		_, err := client.PutMethod(ctx, &apigateway.PutMethodInput{
			RestApiId: api.Id, ResourceId: root, HttpMethod: aws.String(verb),
			AuthorizationType: aws.String(authorizationType),
		})

		return err
	}
	deploy := func(stage string) (*apigateway.CreateDeploymentOutput, error) {
		return client.CreateDeployment(ctx, &apigateway.CreateDeploymentInput{
			RestApiId: api.Id, StageName: aws.String(stage),
		})
	}

	_, err := deploy("dev")
	refused("deploying an API without methods", "BadRequestException", err)

	if err := method(http.MethodGet, "NONE"); err != nil {
		t.Fatalf("PutMethod: %v", err)
	}

	refused("putting a method twice", "ConflictException", method(http.MethodGet, "NONE"))
	refused("an unknown HTTP method", "BadRequestException", method("FETCH", "NONE"))
	refused("CUSTOM without an authorizer", "BadRequestException", method(http.MethodPost, "CUSTOM"))

	_, err = deploy("dev")
	refused("deploying a method without an integration", "BadRequestException", err)

	integration := &apigateway.PutIntegrationInput{
		RestApiId: api.Id, ResourceId: root, HttpMethod: verb,
		Type: types.IntegrationTypeHttpProxy, Uri: aws.String("http://localhost:9/backend"),
	}
	_, err = client.PutIntegration(ctx, integration)
	refused("HTTP_PROXY without an integration method", "BadRequestException", err)

	integration.IntegrationHttpMethod = verb
	if _, err := client.PutIntegration(ctx, integration); err != nil {
		t.Fatalf("PutIntegration: %v", err)
	}

	_, err = deploy("no spaces")
	refused("a stage name with a space", "BadRequestException", err)

	deployment, err := deploy("dev")
	if err != nil {
		t.Fatalf("CreateDeployment: %v", err)
	}

	_, err = client.CreateStage(ctx, &apigateway.CreateStageInput{
		RestApiId: api.Id, StageName: aws.String("dev"), DeploymentId: deployment.Id,
	})
	refused("creating a stage twice", "ConflictException", err)

	_, err = client.DeleteDeployment(ctx, &apigateway.DeleteDeploymentInput{
		RestApiId: api.Id, DeploymentId: deployment.Id,
	})
	refused("deleting the deployment of a stage", "BadRequestException", err)

	items := childResource(t, client, api.Id, aws.ToString(root), "items")
	item := childResource(t, client, api.Id, aws.ToString(items), "{id}")
	childResource(t, client, api.Id, aws.ToString(item), "parts")

	refused("a second resource of one name", "ConflictException", resource(root, "items"))
	refused("a second path variable", "BadRequestException", resource(items, "{name}"))
	refused("a path part with a slash", "BadRequestException", resource(root, "a/b"))

	// A resource goes with everything below it.
	if _, err := client.DeleteResource(ctx, &apigateway.DeleteResourceInput{
		RestApiId: api.Id, ResourceId: items,
	}); err != nil {
		t.Fatalf("DeleteResource: %v", err)
	}

	if parents := resourceParents(t, client, api.Id); !maps.Equal(parents, map[string]string{"/": ""}) {
		t.Errorf("resources after deleting /items = %v, want only the root", parents)
	}
}

// deploymentIDs returns the ids of the API's deployments.
func deploymentIDs(t *testing.T, client *apigateway.Client, apiID *string) []string {
	t.Helper()

	out, err := client.GetDeployments(t.Context(), &apigateway.GetDeploymentsInput{RestApiId: apiID})
	if err != nil {
		t.Fatalf("GetDeployments: %v", err)
	}

	var ids []string
	for _, d := range out.Items {
		ids = append(ids, aws.ToString(d.Id))
	}

	slices.Sort(ids)

	return ids
}

// stageNames returns the names of the API's stages.
func stageNames(t *testing.T, client *apigateway.Client, apiID *string) []string {
	t.Helper()

	out, err := client.GetStages(t.Context(), &apigateway.GetStagesInput{RestApiId: apiID})
	if err != nil {
		t.Fatalf("GetStages: %v", err)
	}

	var names []string
	for _, s := range out.Item {
		names = append(names, aws.ToString(s.StageName))
	}

	slices.Sort(names)

	return names
}

func TestAPIGateway_DeploymentsAndStages(t *testing.T) {
	client := executeAPIClient(t)
	api := createRestAPI(t, client, "apigw-deployments")
	dev := &apigateway.GetStageInput{RestApiId: api.Id, StageName: aws.String("dev")}

	// An API without a method cannot be deployed.
	restRoute(t, client, api.Id, aws.String(rootResourceID(t, client, api.Id)), http.MethodGet, "unused")

	// deployDev deploys to the dev stage and expects it to serve the result.
	deployDev := func() string {
		d, err := client.CreateDeployment(t.Context(), &apigateway.CreateDeploymentInput{
			RestApiId: api.Id, StageName: aws.String("dev"),
		})
		if err != nil {
			t.Fatalf("CreateDeployment: %v", err)
		}

		requireRecent(t, "CreatedDate", d.CreatedDate)

		stage, err := client.GetStage(t.Context(), dev)
		if err != nil {
			t.Fatalf("GetStage: %v", err)
		}

		if aws.ToString(stage.DeploymentId) != aws.ToString(d.Id) {
			t.Errorf("stage deployment = %q, want %q", aws.ToString(stage.DeploymentId), aws.ToString(d.Id))
		}

		return aws.ToString(d.Id)
	}

	first := deployDev()
	second := deployDev()

	stageInput := &apigateway.CreateStageInput{
		RestApiId: api.Id, StageName: aws.String("prod"), DeploymentId: aws.String("nosuchid"),
		Description: aws.String("production"), Variables: map[string]string{"env": "prod"},
	}

	if _, err := client.CreateStage(t.Context(), stageInput); err == nil {
		t.Error("CreateStage accepted a deployment that does not exist")
	}

	stageInput.DeploymentId = aws.String(first)
	if _, err := client.CreateStage(t.Context(), stageInput); err != nil {
		t.Fatalf("CreateStage: %v", err)
	}

	prod := &apigateway.GetStageInput{RestApiId: api.Id, StageName: aws.String("prod")}

	got, err := client.GetStage(t.Context(), prod)
	if err != nil {
		t.Fatalf("GetStage: %v", err)
	}

	golden.New(t, golden.WithIgnoreFields("DeploymentId", "CreatedDate", "LastUpdatedDate", "ResultMetadata")).
		Assert(t.Name()+"_stage", got)

	if names := stageNames(t, client, api.Id); !slices.Equal(names, []string{"dev", "prod"}) {
		t.Errorf("stages = %q, want dev and prod", names)
	}

	if _, err := client.DeleteStage(t.Context(), &apigateway.DeleteStageInput{
		RestApiId: api.Id, StageName: aws.String("prod"),
	}); err != nil {
		t.Fatalf("DeleteStage: %v", err)
	}

	_, err = client.GetStage(t.Context(), prod)
	requireNotFound(t, err)

	both := []string{first, second}
	slices.Sort(both)

	if ids := deploymentIDs(t, client, api.Id); !slices.Equal(ids, both) {
		t.Errorf("deployments = %q, want %q", ids, both)
	}

	// No stage serves the first deployment any more.
	if _, err := client.DeleteDeployment(t.Context(), &apigateway.DeleteDeploymentInput{
		RestApiId: api.Id, DeploymentId: aws.String(first),
	}); err != nil {
		t.Fatalf("DeleteDeployment: %v", err)
	}

	if ids := deploymentIDs(t, client, api.Id); !slices.Equal(ids, []string{second}) {
		t.Errorf("deployments = %q, want only %q", ids, second)
	}
}

func TestAPIGateway_Authorizers(t *testing.T) {
	client := executeAPIClient(t)
	api := createRestAPI(t, client, "apigw-authorizers")

	create := func(
		name string, kind types.AuthorizerType, source *string, ttl *int32,
	) (*apigateway.CreateAuthorizerOutput, error) {
		input := &apigateway.CreateAuthorizerInput{
			RestApiId: api.Id, Name: aws.String(name), Type: kind,
			IdentitySource: source, AuthorizerResultTtlInSeconds: ttl,
		}
		if kind == types.AuthorizerTypeCognitoUserPools {
			input.ProviderARNs = []string{"arn:aws:cognito-idp:us-east-1:000000000000:userpool/us-east-1_pool"}
		} else {
			input.AuthorizerUri = aws.String(lambdaAuthorizerURI("authorizer-crud-fn"))
		}

		return client.CreateAuthorizer(t.Context(), input)
	}

	source := aws.String("method.request.header.Authorization")

	// The cache key of a caching authorizer comes from its identity sources,
	// and its results live an hour at most.
	for name, refused := range map[string]struct {
		kind   types.AuthorizerType
		source *string
		ttl    *int32
	}{
		"caching without an identity source": {kind: types.AuthorizerTypeRequest},
		"a TTL of more than an hour":         {kind: types.AuthorizerTypeRequest, source: source, ttl: aws.Int32(3601)},
		"a negative TTL":                     {kind: types.AuthorizerTypeRequest, source: source, ttl: aws.Int32(-1)},
		"an unknown type":                    {kind: "LAMBDA", source: source},
	} {
		var badRequest *types.BadRequestException

		if _, err := create("refused", refused.kind, refused.source, refused.ttl); !errors.As(err, &badRequest) {
			t.Errorf("%s: %v, want a BadRequestException", name, err)
		}
	}

	cached, err := create("cached", types.AuthorizerTypeRequest, source, nil)
	if err != nil {
		t.Fatalf("CreateAuthorizer: %v", err)
	}

	uncached, err := create("uncached", types.AuthorizerTypeRequest, nil, aws.Int32(0))
	if err != nil {
		t.Fatalf("CreateAuthorizer: %v", err)
	}

	for name, kind := range map[string]types.AuthorizerType{
		"token":   types.AuthorizerTypeToken,
		"cognito": types.AuthorizerTypeCognitoUserPools,
	} {
		if _, err := create(name, kind, source, nil); err != nil {
			t.Fatalf("CreateAuthorizer of type %s: %v", kind, err)
		}
	}

	input := &apigateway.GetAuthorizerInput{RestApiId: api.Id, AuthorizerId: cached.Id}

	got, err := client.GetAuthorizer(t.Context(), input)
	if err != nil {
		t.Fatalf("GetAuthorizer: %v", err)
	}

	// An absent TTL defaults to 300 seconds.
	golden.New(t, golden.WithIgnoreFields("Id", "ResultMetadata")).Assert(t.Name()+"_get", got)

	list := func() []string {
		out, err := client.GetAuthorizers(t.Context(), &apigateway.GetAuthorizersInput{RestApiId: api.Id})
		if err != nil {
			t.Fatalf("GetAuthorizers: %v", err)
		}

		var names []string
		for _, a := range out.Items {
			names = append(names, aws.ToString(a.Name))
		}

		slices.Sort(names)

		return names
	}

	if names := list(); !slices.Equal(names, []string{"cached", "cognito", "token", "uncached"}) {
		t.Errorf("authorizers = %q, want all four", names)
	}

	if aws.ToInt32(uncached.AuthorizerResultTtlInSeconds) != 0 {
		t.Errorf("TTL = %d, want the 0 that was asked for", aws.ToInt32(uncached.AuthorizerResultTtlInSeconds))
	}

	if _, err := client.DeleteAuthorizer(t.Context(), &apigateway.DeleteAuthorizerInput{
		RestApiId: api.Id, AuthorizerId: cached.Id,
	}); err != nil {
		t.Fatalf("DeleteAuthorizer: %v", err)
	}

	_, err = client.GetAuthorizer(t.Context(), input)
	requireNotFound(t, err)
}
