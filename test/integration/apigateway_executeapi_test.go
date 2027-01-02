//go:build integration

package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/apigateway"
	"github.com/aws/aws-sdk-go-v2/service/apigateway/types"
	"github.com/sivchari/golden"
)

var kumoEndpoint = testEndpoint()

// executeAPIClient builds an API Gateway client targeting kumoEndpoint, so
// resources are created on the same server the stage URL is invoked against.
func executeAPIClient(t *testing.T) *apigateway.Client {
	t.Helper()

	return apigateway.NewFromConfig(awsConfig(t), func(o *apigateway.Options) {
		o.BaseEndpoint = aws.String(kumoEndpoint)
	})
}

// rootResourceID returns the id of the "/" resource of a REST API.
func rootResourceID(t *testing.T, client *apigateway.Client, apiID *string) string {
	t.Helper()

	out, err := client.GetResources(t.Context(), &apigateway.GetResourcesInput{RestApiId: apiID})
	if err != nil {
		t.Fatalf("GetResources: %v", err)
	}

	for _, r := range out.Items {
		if r.Path != nil && *r.Path == "/" {
			return *r.Id
		}
	}

	t.Fatal("root resource not found")

	return ""
}

// createLambdaWithEndpoint creates a Lambda function whose InvokeEndpoint is
// the given URL, using the raw HTTP API (InvokeEndpoint is a kumo extension
// the SDK cannot send).
func createLambdaWithEndpoint(t *testing.T, name, invokeEndpoint string) {
	t.Helper()

	body, _ := json.Marshal(map[string]any{
		"FunctionName":   name,
		"Runtime":        "provided.al2",
		"Role":           "arn:aws:iam::000000000000:role/test-role",
		"Handler":        "index.handler",
		"InvokeEndpoint": invokeEndpoint,
		"Code":           map[string]any{"ZipFile": []byte("fake")},
	})

	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost,
		kumoEndpoint+"/2015-03-31/functions", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", lambdaScopeAuthorization)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("create lambda: %v", err)
	}

	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusCreated {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("create lambda status %d: %s", resp.StatusCode, b)
	}

	t.Cleanup(func() {
		delReq, _ := http.NewRequestWithContext(context.Background(), http.MethodDelete,
			kumoEndpoint+"/2015-03-31/functions/"+name, nil)
		delReq.Header.Set("Authorization", lambdaScopeAuthorization)

		if dr, _ := http.DefaultClient.Do(delReq); dr != nil {
			_ = dr.Body.Close()
		}
	})
}

// lambdaBackend creates a function with a unique name served by handler and
// returns that name.
func lambdaBackend(t *testing.T, name string, handler http.HandlerFunc) string {
	t.Helper()

	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)

	fn := uniqueName(name)
	createLambdaWithEndpoint(t, fn, server.URL)

	return fn
}

// lambdaAnswer is a function that always returns response.
func lambdaAnswer(response string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(response))
	}
}

// echoEvent is a function whose proxy response body is the event it received.
// A request for a path ending in /plain gets a response that is no envelope.
func echoEvent(w http.ResponseWriter, r *http.Request) {
	event, _ := io.ReadAll(r.Body)

	if bytes.Contains(event, []byte(`/plain"`)) {
		_, _ = w.Write([]byte(`{"greeting":"hi"}`))

		return
	}

	_ = json.NewEncoder(w).Encode(map[string]any{"statusCode": 200, "body": string(event)})
}

// restRoute puts a method and an AWS_PROXY integration with fn on a resource.
func restRoute(t *testing.T, client *apigateway.Client, apiID, resourceID *string, method, fn string) {
	t.Helper()

	if _, err := client.PutMethod(t.Context(), &apigateway.PutMethodInput{
		RestApiId: apiID, ResourceId: resourceID, HttpMethod: aws.String(method),
		AuthorizationType: aws.String("NONE"),
	}); err != nil {
		t.Fatalf("PutMethod: %v", err)
	}

	if _, err := client.PutIntegration(t.Context(), &apigateway.PutIntegrationInput{
		RestApiId: apiID, ResourceId: resourceID, HttpMethod: aws.String(method),
		Type:                  types.IntegrationTypeAwsProxy,
		IntegrationHttpMethod: aws.String(http.MethodPost),
		Uri:                   aws.String(lambdaAuthorizerURI(fn)),
	}); err != nil {
		t.Fatalf("PutIntegration: %v", err)
	}
}

// childResource creates a resource under parent that is not deleted on its own:
// it goes with its API.
func childResource(t *testing.T, client *apigateway.Client, apiID *string, parent, pathPart string) *string {
	t.Helper()

	out, err := client.CreateResource(t.Context(), &apigateway.CreateResourceInput{
		RestApiId: apiID, ParentId: aws.String(parent), PathPart: aws.String(pathPart),
	})
	if err != nil {
		t.Fatalf("CreateResource: %v", err)
	}

	return out.Id
}

// buildLambdaAPI wires a REST API with a single GET /items route backed by an
// AWS_PROXY Lambda integration, deployed to the given stage. Returns the API id.
func buildLambdaAPI(t *testing.T, client *apigateway.Client, apiName, functionName, stage string) string {
	t.Helper()

	api := createRestAPI(t, client, apiName)
	items := childResource(t, client, api.Id, rootResourceID(t, client, api.Id), "items")
	restRoute(t, client, api.Id, items, http.MethodGet, functionName)

	if _, err := client.CreateDeployment(t.Context(), &apigateway.CreateDeploymentInput{
		RestApiId: api.Id, StageName: aws.String(stage),
	}); err != nil {
		t.Fatalf("CreateDeployment: %v", err)
	}

	return *api.Id
}

// invokeAPI sends req to the virtual-hosted execute-api endpoint of apiID: it
// connects to the kumo server but names {apiId}.execute-api.localhost as host,
// which is how a real client reaches the api_endpoint. target is the path with
// its stage and query.
func invokeAPI(
	t *testing.T, method, apiID, target, body string, header http.Header,
) (*http.Response, string) {
	t.Helper()

	req, err := http.NewRequestWithContext(t.Context(), method, kumoEndpoint+target, strings.NewReader(body))
	if err != nil {
		t.Fatalf("request: %v", err)
	}

	for name, values := range header {
		req.Header[name] = values
	}

	req.Host = apiID + ".execute-api.localhost"

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("call stage: %v", err)
	}

	defer func() { _ = resp.Body.Close() }()

	got, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read response: %v", err)
	}

	return resp, string(got)
}

// callStage invokes a deployed stage and returns the status and body.
func callStage(t *testing.T, method, apiID, stage, path string) (int, string) {
	t.Helper()

	resp, body := invokeAPI(t, method, apiID, "/"+stage+path, "", nil)

	return resp.StatusCode, body
}

// callDefaultStage invokes a deployed $default stage, which unlike a named one
// contributes no path segment to the invoke URL.
func callDefaultStage(t *testing.T, method, apiID, path string) (int, string) {
	t.Helper()

	resp, body := invokeAPI(t, method, apiID, path, "", nil)

	return resp.StatusCode, body
}

// decodeEvent returns the event an echoEvent function received.
func decodeProxyEvent(t *testing.T, resp *http.Response, body string) map[string]any {
	t.Helper()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, body = %q", resp.StatusCode, body)
	}

	var event map[string]any
	if err := json.Unmarshal([]byte(body), &event); err != nil {
		t.Fatalf("decode event %q: %v", body, err)
	}

	return event
}

// requireHeader fails the test unless the event's headers carry value under
// name, whatever its case.
func requireHeader(t *testing.T, event map[string]any, name, value string) {
	t.Helper()

	headers, _ := event["headers"].(map[string]any)
	for key, got := range headers {
		if strings.EqualFold(key, name) && got == value {
			return
		}
	}

	t.Errorf("headers = %v, want %s: %s", headers, name, value)
}

// The payload 1.0 event of a REST API.
// https://docs.aws.amazon.com/apigateway/latest/developerguide/set-up-lambda-proxy-integrations.html
func TestExecuteAPI_LambdaProxy(t *testing.T) {
	client := executeAPIClient(t)
	fn := lambdaBackend(t, "executeapi-event", echoEvent)

	api := createRestAPI(t, client, "executeapi-event")
	items := childResource(t, client, api.Id, rootResourceID(t, client, api.Id), "items")
	item := childResource(t, client, api.Id, aws.ToString(items), "{id}")
	restRoute(t, client, api.Id, items, http.MethodGet, fn)
	restRoute(t, client, api.Id, item, "ANY", fn)

	deployment, err := client.CreateDeployment(t.Context(), &apigateway.CreateDeploymentInput{RestApiId: api.Id})
	if err != nil {
		t.Fatalf("CreateDeployment: %v", err)
	}

	if _, err := client.CreateStage(t.Context(), &apigateway.CreateStageInput{
		RestApiId: api.Id, StageName: aws.String("dev"), DeploymentId: deployment.Id,
		Variables: map[string]string{"env": "staging"},
	}); err != nil {
		t.Fatalf("CreateStage: %v", err)
	}

	resp, body := invokeAPI(t, http.MethodPost, *api.Id, "/dev/items/42?tag=a&tag=b&q=1", "hello",
		http.Header{"X-Custom": {"v"}})
	event := decodeProxyEvent(t, resp, body)
	requireHeader(t, event, "X-Custom", "v")

	// Headers name the client and the server's port.
	delete(event, "headers")
	delete(event, "multiValueHeaders")

	golden.New(t, golden.WithIgnoreFields("requestId", "apiId")).Assert(t.Name()+"_event", event)
}

// What the caller gets for each kind of answer a function can give.
func TestExecuteAPI_LambdaResponse(t *testing.T) {
	client := executeAPIClient(t)

	t.Run("envelope", func(t *testing.T) {
		fn := lambdaBackend(t, "executeapi-envelope", lambdaAnswer(`{"statusCode":201,`+
			`"headers":{"X-Handler":"kumo"},"multiValueHeaders":{"Set-Cookie":["a=1","b=2"]},`+
			`"body":"aGVsbG8=","isBase64Encoded":true}`))
		apiID := buildLambdaAPI(t, client, "executeapi-envelope", fn, "dev")

		resp, body := invokeAPI(t, http.MethodGet, apiID, "/dev/items", "", nil)

		if resp.StatusCode != http.StatusCreated || body != "hello" || resp.Header.Get("X-Handler") != "kumo" {
			t.Errorf("response = %d %v %q", resp.StatusCode, resp.Header, body)
		}

		if cookies := resp.Header.Values("Set-Cookie"); !slices.Equal(cookies, []string{"a=1", "b=2"}) {
			t.Errorf("Set-Cookie = %q, want both", cookies)
		}
	})

	t.Run("no statusCode", func(t *testing.T) {
		fn := lambdaBackend(t, "executeapi-nostatus", lambdaAnswer(`{"greeting":"hi"}`))
		apiID := buildLambdaAPI(t, client, "executeapi-nostatus", fn, "dev")

		if status, body := callStage(t, http.MethodGet, apiID, "dev", "/items"); status != http.StatusBadGateway {
			t.Errorf("status = %d, want 502; body=%q", status, body)
		}
	})

	t.Run("function cannot be invoked", func(t *testing.T) {
		fn := uniqueName("executeapi-noendpoint")
		createLambdaWithEndpoint(t, fn, "")
		apiID := buildLambdaAPI(t, client, "executeapi-noendpoint", fn, "dev")

		if status, body := callStage(t, http.MethodGet, apiID, "dev", "/items"); status < 500 {
			t.Errorf("status = %d, want 5xx; body=%q", status, body)
		}
	})
}

// What matches no stage, resource or method never reaches a function.
func TestExecuteAPI_Routing(t *testing.T) {
	client := executeAPIClient(t)

	var calls atomic.Int32

	fn := lambdaBackend(t, "executeapi-routing", func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		_, _ = w.Write([]byte(`{"statusCode":200}`))
	})
	apiID := buildLambdaAPI(t, client, "executeapi-routing", fn, "dev")

	for name, tt := range map[string]struct {
		method, apiID, target string
		status                int // 0 for any client error
	}{
		"unknown resource": {method: http.MethodGet, apiID: apiID, target: "/dev/nothing", status: http.StatusForbidden},
		"method not put":   {method: http.MethodDelete, apiID: apiID, target: "/dev/items", status: http.StatusForbidden},
		"unknown API":      {method: http.MethodGet, apiID: "nosuchapi", target: "/dev/items", status: http.StatusForbidden},
		"unknown stage":    {method: http.MethodGet, apiID: apiID, target: "/nostage/items"},
	} {
		resp, body := invokeAPI(t, tt.method, tt.apiID, tt.target, "", nil)

		ok := resp.StatusCode == tt.status
		if tt.status == 0 {
			ok = resp.StatusCode >= 400 && resp.StatusCode < 500
		}

		if !ok {
			t.Errorf("%s: status = %d, body = %q", name, resp.StatusCode, body)
		}
	}

	if n := calls.Load(); n != 0 {
		t.Errorf("the function was invoked %d times", n)
	}
}

// echoTarget is an HTTP backend that answers with the path and query it was
// asked for, as they came over the wire.
func echoTarget(t *testing.T) string {
	t.Helper()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprintf(w, "%s %s?%s", r.Method, r.URL.EscapedPath(), r.URL.RawQuery)
	}))
	t.Cleanup(server.Close)

	return server.URL
}

// An HTTP_PROXY integration keeps the query string and fills the placeholders of
// its URI with path parameters.
// https://docs.aws.amazon.com/apigateway/latest/developerguide/api-gateway-set-up-simple-proxy.html
func TestExecuteAPI_HTTPProxyTarget(t *testing.T) {
	client := executeAPIClient(t)
	backend := echoTarget(t)

	api := createRestAPI(t, client, "executeapi-http-target")
	files := childResource(t, client, api.Id, rootResourceID(t, client, api.Id), "files")
	item := childResource(t, client, api.Id, rootResourceID(t, client, api.Id), "items")

	for _, route := range []struct {
		resource *string
		uri      string
		mapping  map[string]string
	}{
		{resource: childResource(t, client, api.Id, aws.ToString(files), "{proxy+}"), uri: "/base/{proxy}?fixed=1"},
		{
			resource: childResource(t, client, api.Id, aws.ToString(item), "{id}"), uri: "/things/{thing}",
			mapping: map[string]string{"integration.request.path.thing": "method.request.path.id"},
		},
	} {
		if _, err := client.PutMethod(t.Context(), &apigateway.PutMethodInput{
			RestApiId: api.Id, ResourceId: route.resource, HttpMethod: aws.String("ANY"),
			AuthorizationType: aws.String("NONE"),
		}); err != nil {
			t.Fatalf("PutMethod: %v", err)
		}

		if _, err := client.PutIntegration(t.Context(), &apigateway.PutIntegrationInput{
			RestApiId: api.Id, ResourceId: route.resource, HttpMethod: aws.String("ANY"),
			Type: types.IntegrationTypeHttpProxy, IntegrationHttpMethod: aws.String("ANY"),
			Uri: aws.String(backend + route.uri), RequestParameters: route.mapping,
		}); err != nil {
			t.Fatalf("PutIntegration: %v", err)
		}
	}

	if _, err := client.CreateDeployment(t.Context(), &apigateway.CreateDeploymentInput{
		RestApiId: api.Id, StageName: aws.String("dev"),
	}); err != nil {
		t.Fatalf("CreateDeployment: %v", err)
	}

	for target, want := range map[string]string{
		"/dev/files/a%20b/c?x=1&x=2&y=%26": "GET /base/a%20b/c?fixed=1&x=1&x=2&y=%26",
		"/dev/items/7?q=1":                 "GET /things/7?q=1",
	} {
		if resp, body := invokeAPI(t, http.MethodGet, *api.Id, target, "", nil); body != want {
			t.Errorf("%s reached %q (%d), want %q", target, body, resp.StatusCode, want)
		}
	}
}

// An API whose default endpoint is disabled answers nothing on it.
func TestExecuteAPI_DisabledEndpoint(t *testing.T) {
	client := executeAPIClient(t)

	api, err := client.CreateRestApi(t.Context(), &apigateway.CreateRestApiInput{
		Name: aws.String("exec-disabled"), DisableExecuteApiEndpoint: true,
	})
	if err != nil {
		t.Fatalf("CreateRestApi: %v", err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteRestApi(context.Background(), &apigateway.DeleteRestApiInput{RestApiId: api.Id})
	})

	items := childResource(t, client, api.Id, rootResourceID(t, client, api.Id), "items")
	restRoute(t, client, api.Id, items, http.MethodGet, "exec-disabled-fn")

	if _, err := client.CreateDeployment(t.Context(), &apigateway.CreateDeploymentInput{
		RestApiId: api.Id, StageName: aws.String("dev"),
	}); err != nil {
		t.Fatalf("CreateDeployment: %v", err)
	}

	status, body := callStage(t, http.MethodGet, *api.Id, "dev", "/items")
	if status != http.StatusForbidden || !strings.Contains(body, `"Forbidden"`) {
		t.Errorf("call = %d %s, want 403 Forbidden", status, body)
	}
}

// echoMapped is a backend that answers with the method, target and X- headers it
// was called with.
func echoMapped(t *testing.T) string {
	t.Helper()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprintf(w, "%s %s?%s", r.Method, r.URL.EscapedPath(), r.URL.RawQuery)

		for _, name := range []string{"X-Caller", "X-Query", "X-Static", "X-Stage"} {
			_, _ = fmt.Fprintf(w, " %s=%s", name, strings.Join(r.Header.Values(name), ","))
		}
	}))
	t.Cleanup(server.Close)

	return server.URL
}

// A REST HTTP_PROXY integration calls its backend with its own method, maps
// request parameters into the headers, query and path, and reads stage variables
// in its URI; a Lambda URI can name the function by a stage variable.
// https://docs.aws.amazon.com/apigateway/latest/developerguide/request-response-data-mappings.html
// https://docs.aws.amazon.com/apigateway/latest/developerguide/aws-api-gateway-stage-variables-reference.html
func TestExecuteAPI_HTTPProxyMappings(t *testing.T) {
	client := executeAPIClient(t)
	api := createRestAPI(t, client, "executeapi-mappings")
	root := rootResourceID(t, client, api.Id)
	item := childResource(t, client, api.Id, aws.ToString(childResource(t, client, api.Id, root, "items")), "{id}")

	if _, err := client.PutMethod(t.Context(), &apigateway.PutMethodInput{
		RestApiId: api.Id, ResourceId: item, HttpMethod: aws.String(http.MethodGet),
		AuthorizationType: aws.String("NONE"),
	}); err != nil {
		t.Fatalf("PutMethod: %v", err)
	}

	if _, err := client.PutIntegration(t.Context(), &apigateway.PutIntegrationInput{
		RestApiId: api.Id, ResourceId: item, HttpMethod: aws.String(http.MethodGet),
		Type: types.IntegrationTypeHttpProxy, IntegrationHttpMethod: aws.String(http.MethodPut),
		Uri: aws.String(echoMapped(t) + "/${stageVariables.root}/things/{thing}"),
		RequestParameters: map[string]string{
			"integration.request.path.thing":        "method.request.querystring.m",
			"integration.request.querystring.id":    "method.request.path.id",
			"integration.request.querystring.user":  "method.request.header.X-User",
			"integration.request.querystring.stage": "context.stage",
			"integration.request.header.X-Query":    "method.request.querystring.m",
			"integration.request.header.X-Static":   "'fixed'",
			"integration.request.header.X-Stage":    "stageVariables.root",
			// A source the request does not have maps nothing.
			"integration.request.header.X-Caller": "method.request.header.X-Absent",
		},
	}); err != nil {
		t.Fatalf("PutIntegration: %v", err)
	}

	restRoute(t, client, api.Id, childResource(t, client, api.Id, root, "fn"), http.MethodGet, "${stageVariables.fn}")

	deployment, err := client.CreateDeployment(t.Context(), &apigateway.CreateDeploymentInput{RestApiId: api.Id})
	if err != nil {
		t.Fatalf("CreateDeployment: %v", err)
	}

	if _, err := client.CreateStage(t.Context(), &apigateway.CreateStageInput{
		RestApiId: api.Id, StageName: aws.String("dev"), DeploymentId: deployment.Id,
		Variables: map[string]string{
			"root": "v1",
			"fn":   lambdaBackend(t, "executeapi-mappings-fn", lambdaAnswer(`{"statusCode":200,"body":"by variable"}`)),
		},
	}); err != nil {
		t.Fatalf("CreateStage: %v", err)
	}

	const want = "PUT /v1/things/5?id=7&m=5&stage=dev&user=ann X-Caller=own X-Query=5 X-Static=fixed X-Stage=v1"

	header := http.Header{"X-User": {"ann"}, "X-Caller": {"own"}}
	if resp, body := invokeAPI(t, http.MethodGet, *api.Id, "/dev/items/7?m=5", "", header); body != want {
		t.Errorf("reached %q (%d), want %q", body, resp.StatusCode, want)
	}

	if resp, body := invokeAPI(t, http.MethodGet, *api.Id, "/dev/fn", "", nil); body != "by variable" {
		t.Errorf("stage variable function = %q (%d), want %q", body, resp.StatusCode, "by variable")
	}
}

// An HTTP_PROXY integration passes the request on and the response back.
func TestExecuteAPI_HTTPProxy(t *testing.T) {
	client := executeAPIClient(t)

	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)

		w.Header().Set("X-Backend", "reached")
		w.WriteHeader(http.StatusTeapot)
		_, _ = fmt.Fprintf(w, "%s %s %s", r.Method, r.Header.Get("X-Custom"), body)
	}))
	t.Cleanup(backend.Close)

	api := createRestAPI(t, client, "executeapi-http")
	ping := childResource(t, client, api.Id, rootResourceID(t, client, api.Id), "ping")

	if _, err := client.PutMethod(t.Context(), &apigateway.PutMethodInput{
		RestApiId: api.Id, ResourceId: ping, HttpMethod: aws.String("ANY"), AuthorizationType: aws.String("NONE"),
	}); err != nil {
		t.Fatalf("PutMethod: %v", err)
	}

	if _, err := client.PutIntegration(t.Context(), &apigateway.PutIntegrationInput{
		RestApiId: api.Id, ResourceId: ping, HttpMethod: aws.String("ANY"),
		Type:                  types.IntegrationTypeHttpProxy,
		IntegrationHttpMethod: aws.String("ANY"),
		Uri:                   aws.String(backend.URL),
	}); err != nil {
		t.Fatalf("PutIntegration: %v", err)
	}

	if _, err := client.CreateDeployment(t.Context(), &apigateway.CreateDeploymentInput{
		RestApiId: api.Id, StageName: aws.String("dev"),
	}); err != nil {
		t.Fatalf("CreateDeployment: %v", err)
	}

	resp, body := invokeAPI(t, http.MethodPut, *api.Id, "/dev/ping", "payload", http.Header{"X-Custom": {"v"}})

	if resp.StatusCode != http.StatusTeapot || resp.Header.Get("X-Backend") != "reached" || body != "PUT v payload" {
		t.Errorf("response = %d %v %q", resp.StatusCode, resp.Header, body)
	}
}
