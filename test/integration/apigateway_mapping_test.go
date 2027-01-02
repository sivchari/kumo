//go:build integration

package integration

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/apigateway"
	"github.com/aws/aws-sdk-go-v2/service/apigateway/types"
)

// restMethod is a method of a REST API under test.
type restMethod struct {
	client   *apigateway.Client
	api      *string
	resource *string
	verb     string
}

// newRestMethod puts a method without authorization on the resource.
func newRestMethod(t *testing.T, client *apigateway.Client, apiID, resourceID *string, verb string) restMethod {
	t.Helper()

	if _, err := client.PutMethod(t.Context(), &apigateway.PutMethodInput{
		RestApiId: apiID, ResourceId: resourceID, HttpMethod: aws.String(verb),
		AuthorizationType: aws.String("NONE"),
	}); err != nil {
		t.Fatalf("PutMethod: %v", err)
	}

	return restMethod{client: client, api: apiID, resource: resourceID, verb: verb}
}

func (m restMethod) integrate(t *testing.T, input apigateway.PutIntegrationInput) {
	t.Helper()

	input.RestApiId, input.ResourceId, input.HttpMethod = m.api, m.resource, aws.String(m.verb)
	if _, err := m.client.PutIntegration(t.Context(), &input); err != nil {
		t.Fatalf("PutIntegration: %v", err)
	}
}

// declare puts a method response with the headers.
func (m restMethod) declare(t *testing.T, status string, headers ...string) {
	t.Helper()

	parameters := map[string]bool{}
	for _, header := range headers {
		parameters["method.response.header."+header] = false
	}

	if _, err := m.client.PutMethodResponse(t.Context(), &apigateway.PutMethodResponseInput{
		RestApiId: m.api, ResourceId: m.resource, HttpMethod: aws.String(m.verb),
		StatusCode: aws.String(status), ResponseParameters: parameters,
	}); err != nil {
		t.Fatalf("PutMethodResponse %s: %v", status, err)
	}
}

func (m restMethod) respond(t *testing.T, input apigateway.PutIntegrationResponseInput) {
	t.Helper()

	input.RestApiId, input.ResourceId, input.HttpMethod = m.api, m.resource, aws.String(m.verb)
	if _, err := m.client.PutIntegrationResponse(t.Context(), &input); err != nil {
		t.Fatalf("PutIntegrationResponse %s: %v", aws.ToString(input.StatusCode), err)
	}
}

func deployStage(t *testing.T, client *apigateway.Client, apiID *string) {
	t.Helper()

	if _, err := client.CreateDeployment(t.Context(), &apigateway.CreateDeploymentInput{
		RestApiId: apiID, StageName: aws.String("dev"),
	}); err != nil {
		t.Fatalf("CreateDeployment: %v", err)
	}
}

// A CORS preflight as Terraform and CDK set it up: a MOCK integration whose
// response carries the headers.
// https://docs.aws.amazon.com/apigateway/latest/developerguide/how-to-cors.html
func TestExecuteAPI_MockCORSPreflight(t *testing.T) {
	client := executeAPIClient(t)
	api := createRestAPI(t, client, "executeapi-mock-cors")
	options := newRestMethod(t, client, api.Id, aws.String(rootResourceID(t, client, api.Id)), http.MethodOptions)
	options.integrate(t, apigateway.PutIntegrationInput{
		Type:                types.IntegrationTypeMock,
		RequestTemplates:    map[string]string{"application/json": "{ statusCode: 200 }"},
		PassthroughBehavior: aws.String("NEVER"),
	})

	_, err := client.PutIntegrationResponse(t.Context(), &apigateway.PutIntegrationResponseInput{
		RestApiId: api.Id, ResourceId: options.resource, HttpMethod: aws.String(http.MethodOptions),
		StatusCode:         aws.String("200"),
		ResponseParameters: map[string]string{"method.response.header.Access-Control-Allow-Origin": "'*'"},
	})
	requireAPIError(t, err, "BadRequestException")

	options.declare(t, "200", "Access-Control-Allow-Origin")
	options.respond(t, apigateway.PutIntegrationResponseInput{
		StatusCode:         aws.String("200"),
		ResponseParameters: map[string]string{"method.response.header.Access-Control-Allow-Origin": "'*'"},
	})

	_, err = client.PutMethodResponse(t.Context(), &apigateway.PutMethodResponseInput{
		RestApiId: api.Id, ResourceId: options.resource, HttpMethod: aws.String(http.MethodOptions),
		StatusCode: aws.String("200"),
	})
	requireAPIError(t, err, "ConflictException")

	deployStage(t, client, api.Id)

	resp, body := invokeAPI(t, http.MethodOptions, *api.Id, "/dev", "", nil)
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Access-Control-Allow-Origin") != "*" || body != "" {
		t.Errorf("preflight = %d %q, headers %v", resp.StatusCode, body, resp.Header)
	}

	resp, body = invokeAPI(t, http.MethodOptions, *api.Id, "/dev", "x", http.Header{"Content-Type": {"text/xml"}})
	if resp.StatusCode != http.StatusUnsupportedMediaType {
		t.Errorf("unmapped content type = %d %q, want 415", resp.StatusCode, body)
	}
}

// An HTTP integration sends what is mapped to it, and answers with the
// integration response the backend's status selects.
// https://docs.aws.amazon.com/apigateway/latest/developerguide/api-gateway-integration-settings-integration-response.html
func TestExecuteAPI_HTTPIntegrationResponses(t *testing.T) {
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		codes := map[string]int{"200": http.StatusOK, "410": http.StatusGone, "500": http.StatusInternalServerError}

		w.Header().Set("X-Backend", "yes")
		w.WriteHeader(codes[r.URL.Query().Get("code")])
		_, _ = fmt.Fprintf(w, `{"name":"kumo","query":%q}`, r.URL.RawQuery)
	}))
	t.Cleanup(backend.Close)

	client := executeAPIClient(t)
	api := createRestAPI(t, client, "executeapi-http-responses")
	get := newRestMethod(t, client, api.Id, aws.String(rootResourceID(t, client, api.Id)), http.MethodGet)
	get.integrate(t, apigateway.PutIntegrationInput{
		Type: types.IntegrationTypeHttp, IntegrationHttpMethod: aws.String(http.MethodGet), Uri: aws.String(backend.URL),
		RequestParameters: map[string]string{"integration.request.querystring.code": "method.request.querystring.want"},
	})
	get.declare(t, "200", "X-Name", "X-From")
	get.declare(t, "404")
	get.respond(t, apigateway.PutIntegrationResponseInput{
		StatusCode: aws.String("200"),
		ResponseTemplates: map[string]string{
			"application/json": `{"n":$input.json('$.name'),"q":"$input.path('$.query')"}`,
		},
		ResponseParameters: map[string]string{
			"method.response.header.X-Name": "integration.response.body.name",
			"method.response.header.X-From": "integration.response.header.X-Backend",
		},
	})
	get.respond(t, apigateway.PutIntegrationResponseInput{
		StatusCode: aws.String("404"), SelectionPattern: aws.String(`4\d{2}`),
		ResponseTemplates: map[string]string{"application/json": `{"error":"missing"}`},
	})
	get.respond(t, apigateway.PutIntegrationResponseInput{
		StatusCode: aws.String("503"), SelectionPattern: aws.String("500"),
	})
	deployStage(t, client, api.Id)

	// A change after the deployment is not served before the next one.
	if _, err := client.UpdateIntegrationResponse(t.Context(), &apigateway.UpdateIntegrationResponseInput{
		RestApiId: api.Id, ResourceId: get.resource, HttpMethod: aws.String(http.MethodGet),
		StatusCode:      aws.String("404"),
		PatchOperations: []types.PatchOperation{replaceOp("/responseTemplates/application~1json", "changed")},
	}); err != nil {
		t.Fatalf("UpdateIntegrationResponse: %v", err)
	}

	for _, tt := range []struct {
		want   string
		status int
		body   string
	}{
		{want: "200", status: http.StatusOK, body: `{"n":"kumo","q":"code=200"}`},
		{want: "410", status: http.StatusNotFound, body: `{"error":"missing"}`},
		// The selected status code has no method response.
		{want: "500", status: http.StatusInternalServerError, body: `{"message":"Internal server error"}` + "\n"},
	} {
		resp, body := invokeAPI(t, http.MethodGet, *api.Id, "/dev?secret=1&want="+tt.want, "", nil)
		if resp.StatusCode != tt.status || body != tt.body {
			t.Errorf("want=%s: %d %q, want %d %q", tt.want, resp.StatusCode, body, tt.status, tt.body)
		}

		if tt.status == http.StatusOK && (resp.Header.Get("X-Name") != "kumo" || resp.Header.Get("X-From") != "yes") {
			t.Errorf("mapped headers = %v", resp.Header)
		}
	}
}

// An AWS integration gives the function what the request template makes, and
// selects the response of a failed function by its errorMessage.
// https://docs.aws.amazon.com/apigateway/latest/developerguide/handle-errors-in-lambda-integration.html
func TestExecuteAPI_LambdaCustomIntegration(t *testing.T) {
	fn := lambdaBackend(t, "executeapi-custom", func(w http.ResponseWriter, r *http.Request) {
		event, _ := io.ReadAll(r.Body)

		if string(event) == `{"id":"bad"}` {
			w.Header().Set("X-Amz-Function-Error", "Unhandled")
			_, _ = w.Write([]byte(`{"errorMessage":"[BadRequest] bad id"}`))

			return
		}

		_, _ = fmt.Fprintf(w, `{"got":%s}`, event)
	})

	client := executeAPIClient(t)
	api := createRestAPI(t, client, "executeapi-lambda-custom")
	id := childResource(t, client, api.Id, rootResourceID(t, client, api.Id), "{id}")
	get := newRestMethod(t, client, api.Id, id, http.MethodGet)
	get.integrate(t, apigateway.PutIntegrationInput{
		Type: types.IntegrationTypeAws, IntegrationHttpMethod: aws.String(http.MethodPost),
		Uri:              aws.String(lambdaAuthorizerURI(fn)),
		RequestTemplates: map[string]string{"application/json": `{"id":"$input.params('id')"}`},
	})
	get.declare(t, "200")
	get.declare(t, "400")
	get.respond(t, apigateway.PutIntegrationResponseInput{StatusCode: aws.String("200")})
	get.respond(t, apigateway.PutIntegrationResponseInput{
		StatusCode: aws.String("400"), SelectionPattern: aws.String(`\[BadRequest\].*`),
	})
	deployStage(t, client, api.Id)

	status, body := callStage(t, http.MethodGet, *api.Id, "dev", "/7")
	if status != http.StatusOK || body != `{"got":{"id":"7"}}` {
		t.Errorf("success = %d %q", status, body)
	}

	status, body = callStage(t, http.MethodGet, *api.Id, "dev", "/bad")
	if status != http.StatusBadRequest || body != `{"errorMessage":"[BadRequest] bad id"}` {
		t.Errorf("failure = %d %q", status, body)
	}
}

// A request parameter can come from the body, which the backend still receives.
// https://docs.aws.amazon.com/apigateway/latest/developerguide/request-response-data-mappings.html
func TestExecuteAPI_MapsFromBody(t *testing.T) {
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		_, _ = fmt.Fprintf(w, "%s|%s|%s", r.Header.Get("X-Pet"), r.URL.RawQuery, body)
	}))
	t.Cleanup(backend.Close)

	client := executeAPIClient(t)
	api := createRestAPI(t, client, "executeapi-body-mapping")
	post := newRestMethod(t, client, api.Id, aws.String(rootResourceID(t, client, api.Id)), http.MethodPost)
	post.integrate(t, apigateway.PutIntegrationInput{
		Type: types.IntegrationTypeHttpProxy, IntegrationHttpMethod: aws.String(http.MethodPost),
		Uri: aws.String(backend.URL),
		RequestParameters: map[string]string{
			"integration.request.header.X-Pet":        "method.request.body.pets[0].name",
			"integration.request.querystring.count":   "method.request.body.count",
			"integration.request.querystring.missing": "method.request.body.none",
		},
	})
	deployStage(t, client, api.Id)

	const sent = `{"pets":[{"name":"tama"}],"count":2}`

	resp, body := invokeAPI(t, http.MethodPost, *api.Id, "/dev", sent, nil)
	if want := "tama|count=2|" + sent; resp.StatusCode != http.StatusOK || body != want {
		t.Errorf("POST = %d %q, want %q", resp.StatusCode, body, want)
	}
}

// Method and integration responses are read back with their method, changed
// and removed.
func TestAPIGateway_Responses(t *testing.T) {
	client := executeAPIClient(t)
	api := createRestAPI(t, client, "apigw-responses")
	method := newRestMethod(t, client, api.Id, aws.String(rootResourceID(t, client, api.Id)), http.MethodGet)
	method.integrate(t, apigateway.PutIntegrationInput{Type: types.IntegrationTypeMock})
	method.declare(t, "200")
	method.respond(t, apigateway.PutIntegrationResponseInput{StatusCode: aws.String("200")})

	if _, err := client.UpdateMethodResponse(t.Context(), &apigateway.UpdateMethodResponseInput{
		RestApiId: api.Id, ResourceId: method.resource, HttpMethod: aws.String(http.MethodGet),
		StatusCode: aws.String("200"),
		PatchOperations: []types.PatchOperation{{
			Op: types.OpAdd, Path: aws.String("/responseModels/application~1json"), Value: aws.String("Empty"),
		}},
	}); err != nil {
		t.Fatalf("UpdateMethodResponse: %v", err)
	}

	got, err := client.GetMethod(t.Context(), &apigateway.GetMethodInput{
		RestApiId: api.Id, ResourceId: method.resource, HttpMethod: aws.String(http.MethodGet),
	})
	if err != nil {
		t.Fatalf("GetMethod: %v", err)
	}

	if got.MethodResponses["200"].ResponseModels["application/json"] != "Empty" ||
		got.MethodIntegration.IntegrationResponses["200"].StatusCode == nil {
		t.Errorf("GetMethod = responses %+v, integration responses %+v",
			got.MethodResponses, got.MethodIntegration.IntegrationResponses)
	}

	if _, err := client.DeleteIntegrationResponse(t.Context(), &apigateway.DeleteIntegrationResponseInput{
		RestApiId: api.Id, ResourceId: method.resource, HttpMethod: aws.String(http.MethodGet),
		StatusCode: aws.String("200"),
	}); err != nil {
		t.Fatalf("DeleteIntegrationResponse: %v", err)
	}

	if _, err := client.DeleteMethodResponse(t.Context(), &apigateway.DeleteMethodResponseInput{
		RestApiId: api.Id, ResourceId: method.resource, HttpMethod: aws.String(http.MethodGet),
		StatusCode: aws.String("200"),
	}); err != nil {
		t.Fatalf("DeleteMethodResponse: %v", err)
	}

	_, err = client.GetIntegrationResponse(t.Context(), &apigateway.GetIntegrationResponseInput{
		RestApiId: api.Id, ResourceId: method.resource, HttpMethod: aws.String(http.MethodGet),
		StatusCode: aws.String("200"),
	})
	requireAPIError(t, err, "NotFoundException")

	_, err = client.GetMethodResponse(t.Context(), &apigateway.GetMethodResponseInput{
		RestApiId: api.Id, ResourceId: method.resource, HttpMethod: aws.String(http.MethodGet),
		StatusCode: aws.String("200"),
	})
	requireAPIError(t, err, "NotFoundException")
}
