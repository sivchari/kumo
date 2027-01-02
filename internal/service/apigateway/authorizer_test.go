package apigateway

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/sivchari/kumo/internal/service/execapi"
)

const (
	testMethodArn = "arn:aws:execute-api:us-east-1:000000000000:abc123/dev/GET/items"
	testStage     = "dev"
	testItemsPath = "/items"

	authHeaderSource = "method.request.header.Authorization"

	// authorizerFnURI is a REST-form authorizerUri whose function is "authz-fn".
	authorizerFnURI = "arn:aws:apigateway:us-east-1:lambda:path/2015-03-31/functions/" +
		"arn:aws:lambda:us-east-1:000000000000:function:authz-fn/invocations"

	allowPolicyAll = `{"principalId":"u","policyDocument":{"Version":"2012-10-17",` +
		`"Statement":[{"Action":"execute-api:Invoke","Effect":"Allow","Resource":"*"}]}}`
)

// fakeLambda stands in for kumo's Lambda invoke endpoint, which is how the
// execute-api data plane reaches an authorizer function.
type fakeLambda struct {
	url       string
	calls     atomic.Int32
	lastEvent []byte
}

// newFakeLambda starts a fake invoke endpoint answering status and response.
func newFakeLambda(t *testing.T, status int, response string) *fakeLambda {
	t.Helper()

	f := &fakeLambda{}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.calls.Add(1)
		f.lastEvent, _ = io.ReadAll(r.Body)

		w.WriteHeader(status)
		_, _ = w.Write([]byte(response))
	}))
	t.Cleanup(server.Close)

	f.url = server.URL

	return f
}

// newAuthorizerService returns a Service whose invocations reach lambda, with
// one REST API holding one REQUEST authorizer that caches nothing.
func newAuthorizerService(
	t *testing.T, lambda *fakeLambda, uri, identitySource string,
) (svc *Service, apiID, authID string) {
	t.Helper()

	svc = New(NewMemoryStorage())
	svc.baseURL = lambda.url

	api, err := svc.storage.CreateRestAPI(t.Context(), &CreateRestAPIRequest{Name: "test"})
	if err != nil {
		t.Fatalf("CreateRestAPI: %v", err)
	}

	ttl := int32(0)

	authorizer, err := svc.storage.CreateAuthorizer(t.Context(), api.ID, &CreateAuthorizerRequest{
		Name:                         "a",
		Type:                         authorizerTypeRequest,
		AuthorizerURI:                uri,
		IdentitySource:               identitySource,
		AuthorizerResultTTLInSeconds: &ttl,
	})
	if err != nil {
		t.Fatalf("CreateAuthorizer: %v", err)
	}

	return svc, api.ID, authorizer.ID
}

// authorizerTarget is the resolved method of a CUSTOM-authorized GET /items.
func authorizerTarget(authID string, pathParams, stageVars map[string]string) *resolvedTarget {
	return &resolvedTarget{
		path:       testItemsPath,
		resource:   &Resource{ID: "res123", Path: testItemsPath},
		method:     Method{HTTPMethod: http.MethodGet, AuthorizationType: authTypeCustom, AuthorizerID: authID},
		stage:      &Stage{StageName: testStage, Variables: stageVars},
		pathParams: pathParams,
	}
}

// A request must not get through because the authorizer could not be run.
func TestAuthorize_FailsClosed(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		authID string // overrides the created authorizer when set
		uri    string
		status int
	}{
		"authorizer of the method was deleted": {authID: "gone", uri: authorizerFnURI, status: http.StatusOK},
		"authorizerUri names no function":      {uri: "", status: http.StatusOK},
		"function cannot be invoked":           {uri: authorizerFnURI, status: http.StatusBadGateway},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			lambda := newFakeLambda(t, tt.status, allowPolicyAll)
			svc, apiID, authID := newAuthorizerService(t, lambda, tt.uri, "")

			if tt.authID != "" {
				authID = tt.authID
			}

			r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, testItemsPath, http.NoBody)

			got := svc.authorize(r, apiID, testStage, authorizerTarget(authID, nil, nil))
			if got != http.StatusInternalServerError {
				t.Errorf("authorize = %d, want 500", got)
			}
		})
	}
}

// A REQUEST authorizer runs only when every identity source has a value.
func TestAuthorize_IdentitySources(t *testing.T) {
	t.Parallel()

	const both = authHeaderSource + ", context.stage"

	for name, tt := range map[string]struct {
		source    string
		url       string
		header    string
		stageVars map[string]string
		want      int
	}{
		"header":                  {source: authHeaderSource, url: testItemsPath, header: "x"},
		"header missing":          {source: authHeaderSource, url: testItemsPath, want: http.StatusUnauthorized},
		"query string":            {source: "method.request.querystring.token", url: testItemsPath + "?token=x"},
		"query string missing":    {source: "method.request.querystring.token", url: testItemsPath, header: "x", want: http.StatusUnauthorized},
		"stage variable":          {source: "stageVariables.key", url: testItemsPath, stageVars: map[string]string{"key": "x"}},
		"context":                 {source: "context.accountId", url: testItemsPath},
		"second of two missing":   {source: "context.stage," + authHeaderSource, url: testItemsPath, want: http.StatusUnauthorized},
		"both of two":             {source: both, url: testItemsPath, header: "x"},
		"source kumo cannot read": {source: "method.request.path.id", url: testItemsPath, want: http.StatusInternalServerError},
		"none configured":         {url: testItemsPath},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			lambda := newFakeLambda(t, http.StatusOK, allowPolicyAll)
			svc, apiID, authID := newAuthorizerService(t, lambda, authorizerFnURI, tt.source)

			r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, tt.url, http.NoBody)
			if tt.header != "" {
				r.Header.Set("Authorization", tt.header)
			}

			got := svc.authorize(r, apiID, testStage, authorizerTarget(authID, nil, tt.stageVars))
			if got != tt.want {
				t.Errorf("authorize = %d, want %d", got, tt.want)
			}

			wantCalls := int32(0)
			if tt.want == 0 {
				wantCalls = 1
			}

			if calls := lambda.calls.Load(); calls != wantCalls {
				t.Errorf("authorizer invoked %d times, want %d", calls, wantCalls)
			}
		})
	}
}

// sendAuthorizerEvent authorizes r and returns the event the function received,
// without its requestId.
func sendAuthorizerEvent(
	t *testing.T, r *http.Request, pathParams, stageVars map[string]string,
) (event map[string]any, apiID string) {
	t.Helper()

	lambda := newFakeLambda(t, http.StatusOK, allowPolicyAll)
	svc, apiID, authID := newAuthorizerService(t, lambda, authorizerFnURI, "")

	if got := svc.authorize(r, apiID, testStage, authorizerTarget(authID, pathParams, stageVars)); got != 0 {
		t.Fatalf("authorize = %d, want 0", got)
	}

	if err := json.Unmarshal(lambda.lastEvent, &event); err != nil {
		t.Fatalf("authorizer event: %v (%s)", err, lambda.lastEvent)
	}

	requestContext, _ := event["requestContext"].(map[string]any)
	if id, _ := requestContext["requestId"].(string); id == "" {
		t.Errorf("requestContext.requestId is empty")
	}

	delete(requestContext, "requestId")

	return event, apiID
}

// assertJSON compares got with the JSON document want.
func assertJSON(t *testing.T, got any, want string) {
	t.Helper()

	var decoded any
	if err := json.Unmarshal([]byte(want), &decoded); err != nil {
		t.Fatalf("want is not JSON: %v", err)
	}

	gotJSON, err := json.Marshal(got)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	wantJSON, err := json.Marshal(decoded)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	if !bytes.Equal(gotJSON, wantJSON) {
		t.Errorf("got  %s\nwant %s", gotJSON, wantJSON)
	}
}

// https://docs.aws.amazon.com/apigateway/latest/developerguide/api-gateway-lambda-authorizer-input.html
func TestAuthorize_Event(t *testing.T) {
	t.Parallel()

	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, testItemsPath+"?foo=bar", http.NoBody)
	r.RemoteAddr = "192.0.2.1:1234"
	r.Header.Set("Authorization", "Bearer x")
	r.Header.Set("X-Api-Key", "k")

	event, apiID := sendAuthorizerEvent(t, r, map[string]string{"id": "1"}, map[string]string{"v": "sv"})

	assertJSON(t, event, `{
		"type": "REQUEST",
		"methodArn": "arn:aws:execute-api:us-east-1:000000000000:`+apiID+`/dev/GET/items",
		"resource": "/items",
		"path": "/items",
		"httpMethod": "GET",
		"headers": {"Authorization": "Bearer x", "X-Api-Key": "k"},
		"queryStringParameters": {"foo": "bar"},
		"pathParameters": {"id": "1"},
		"stageVariables": {"v": "sv"},
		"requestContext": {
			"path": "/dev/items",
			"accountId": "000000000000",
			"resourceId": "res123",
			"stage": "dev",
			"identity": {"apiKey": "k", "sourceIp": "192.0.2.1"},
			"resourcePath": "/items",
			"httpMethod": "GET",
			"apiId": "`+apiID+`"
		}
	}`)
}

// An authorizer indexes the parameter groups of a request that has none.
func TestAuthorize_EventEmptyParameterGroups(t *testing.T) {
	t.Parallel()

	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, testItemsPath, http.NoBody)
	event, _ := sendAuthorizerEvent(t, r, nil, nil)

	for _, key := range []string{"headers", "queryStringParameters", "pathParameters", "stageVariables"} {
		assertJSON(t, event[key], `{}`)
	}
}

func TestEvaluateAuthorizerResponse(t *testing.T) {
	t.Parallel()

	const (
		other = "arn:aws:execute-api:us-east-1:000000000000:abc123/dev/POST/items"
		allow = `{"Effect":"Allow","Resource":"*"}`
	)

	policy := func(statements string) string {
		return `{"principalId":"u","policyDocument":{"Version":"2012-10-17","Statement":[` + statements + `]}}`
	}
	allowOf := func(resource string) string {
		return policy(`{"Effect":"Allow","Resource":"` + resource + `"}`)
	}
	allowTo := func(action string) string {
		return policy(`{"Action":` + action + `,"Effect":"Allow","Resource":"*"}`)
	}

	for name, tt := range map[string]struct {
		payload string
		want    int
	}{
		"method ARN":              {payload: allowOf(testMethodArn)},
		"star across segments":    {payload: allowOf("arn:aws:execute-api:us-east-1:000000000000:abc123/*")},
		"question mark":           {payload: allowOf("arn:aws:execute-api:us-east-1:000000000000:abc12?/dev/GET/items")},
		"one of several":          {payload: policy(`{"Effect":"Allow","Resource":["` + other + `","` + testMethodArn + `"]}`)},
		"another method":          {payload: allowOf(other), want: http.StatusForbidden},
		"only a prefix of it":     {payload: allowOf(strings.TrimSuffix(testMethodArn, "s")), want: http.StatusForbidden},
		"deny wins over allow":    {payload: policy(allow + `,{"Effect":"Deny","Resource":"` + testMethodArn + `"}`), want: http.StatusForbidden},
		"invoke action":           {payload: allowTo(`"execute-api:Invoke"`)},
		"action in another case":  {payload: allowTo(`"Execute-API:invoke"`)},
		"action wildcard":         {payload: allowTo(`["s3:GetObject","execute-api:*"]`)},
		"every action":            {payload: allowTo(`"*"`)},
		"another action":          {payload: allowTo(`"s3:GetObject"`), want: http.StatusForbidden},
		"deny of another action":  {payload: policy(allow + `,{"Action":"s3:*","Effect":"Deny","Resource":"*"}`)},
		"policy of HTTP APIs":     {payload: `{"isAuthorized":true}`, want: http.StatusInternalServerError},
		"policy without a caller": {payload: `{"policyDocument":{"Statement":[` + allow + `]}}`, want: http.StatusInternalServerError},
		"not JSON":                {payload: `Allow`, want: http.StatusInternalServerError},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			if got := evaluateAuthorizerResponse([]byte(tt.payload), testMethodArn); got != tt.want {
				t.Errorf("evaluateAuthorizerResponse(%s) = %d, want %d", tt.payload, got, tt.want)
			}
		})
	}
}

func TestAuthorizerCache_Expires(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		var cache authorizerCache

		cache.put("k", []byte("policy"), (&Authorizer{AuthorizerResultTTLInSeconds: 300}).cacheTTL())

		time.Sleep(299 * time.Second)

		if _, ok := cache.get("k"); !ok {
			t.Error("result dropped before its TTL of 300 seconds")
		}

		time.Sleep(time.Second)

		if _, ok := cache.get("k"); ok {
			t.Error("result still cached after its TTL of 300 seconds")
		}
	})
}

// kumo does not substitute stage variables into URIs, so a qualifier named by
// one must not become part of the function name.
func TestLambdaFunctionNameFromURI_StageVariableQualifier(t *testing.T) {
	t.Parallel()

	const uri = "arn:aws:apigateway:us-east-1:lambda:path/2015-03-31/functions/" +
		"arn:aws:lambda:us-east-1:000000000000:function:fn:${stageVariables.alias}/invocations"

	if got := execapi.LambdaFunctionNameFromURI(uri); got != "fn" {
		t.Errorf("LambdaFunctionNameFromURI = %q, want fn", got)
	}
}
