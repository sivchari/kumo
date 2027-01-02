//go:build integration

package integration

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/apigatewayv2"
	"github.com/aws/aws-sdk-go-v2/service/apigatewayv2/types"
	"github.com/sivchari/golden"
)

func executeAPIV2Client(t *testing.T) *apigatewayv2.Client {
	t.Helper()

	return apigatewayv2.NewFromConfig(awsConfig(t), func(o *apigatewayv2.Options) {
		o.BaseEndpoint = aws.String(kumoEndpoint)
	})
}

// httpIntegration adds an AWS_PROXY integration with fn, with the default
// payload format, and returns the target routes name it by.
func httpIntegration(t *testing.T, client *apigatewayv2.Client, apiID *string, fn string) string {
	t.Helper()

	out, err := client.CreateIntegration(t.Context(), &apigatewayv2.CreateIntegrationInput{
		ApiId:           apiID,
		IntegrationType: types.IntegrationTypeAwsProxy,
		IntegrationUri:  aws.String("arn:aws:lambda:us-east-1:000000000000:function:" + fn),
	})
	if err != nil {
		t.Fatalf("CreateIntegration: %v", err)
	}

	return "integrations/" + aws.ToString(out.IntegrationId)
}

// httpRoute adds a route.
func httpRoute(t *testing.T, client *apigatewayv2.Client, input *apigatewayv2.CreateRouteInput) {
	t.Helper()

	if _, err := client.CreateRoute(t.Context(), input); err != nil {
		t.Fatalf("CreateRoute: %v", err)
	}
}

// httpStage deploys the API to a stage.
func httpStage(t *testing.T, client *apigatewayv2.Client, apiID *string, name string, variables map[string]string) {
	t.Helper()

	if _, err := client.CreateStage(t.Context(), &apigatewayv2.CreateStageInput{
		ApiId: apiID, StageName: aws.String(name), AutoDeploy: aws.Bool(true), StageVariables: variables,
	}); err != nil {
		t.Fatalf("CreateStage: %v", err)
	}
}

// The payload 2.0 event of an HTTP API.
// https://docs.aws.amazon.com/apigateway/latest/developerguide/http-api-develop-integrations-lambda.html
func TestExecuteAPIV2_LambdaProxy(t *testing.T) {
	client := executeAPIV2Client(t)
	apiID := createHTTPAPI(t, client, "executeapi-v2-event")
	target := httpIntegration(t, client, apiID, lambdaBackend(t, "executeapi-v2-event", echoEvent))

	for _, key := range []string{"POST /items/{id}", "GET /plain"} {
		httpRoute(t, client, &apigatewayv2.CreateRouteInput{
			ApiId: apiID, RouteKey: aws.String(key), Target: aws.String(target),
		})
	}

	httpStage(t, client, apiID, "dev", map[string]string{"env": "staging"})

	resp, body := invokeAPI(t, http.MethodPost, *apiID, "/dev/items/42?q=1", "hello", http.Header{"X-Custom": {"v"}})
	event := decodeProxyEvent(t, resp, body)
	requireHeader(t, event, "X-Custom", "v")

	// Headers name the client and the server's port.
	delete(event, "headers")

	golden.New(t, golden.WithIgnoreFields(
		"requestId", "apiId", "sourceIp", "time", "timeEpoch", "domainName", "domainPrefix",
	)).Assert(t.Name()+"_event", event)

	// A 2.0 response without a statusCode is the body of a 200.
	if status, body := callStage(t, http.MethodGet, *apiID, "dev", "/plain"); status != http.StatusOK ||
		body != `{"greeting":"hi"}` {
		t.Errorf("plain response = %d %q", status, body)
	}
}

// How payload 2.0 carries what differs from the request as sent: header names,
// repeated values, cookies, a body that is not text, and who called when.
// https://docs.aws.amazon.com/apigateway/latest/developerguide/http-api-develop-integrations-lambda.html
func TestExecuteAPIV2_PayloadFormat2(t *testing.T) {
	client := executeAPIV2Client(t)
	fn := lambdaBackend(t, "executeapi-v2-format", func(w http.ResponseWriter, r *http.Request) {
		event, _ := io.ReadAll(r.Body)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"statusCode": 200, "cookies": []string{"c=3", "d=4"}, "body": string(event),
		})
	})
	apiID := createHTTPAPI(t, client, "executeapi-v2-format")
	httpRoute(t, client, &apigatewayv2.CreateRouteInput{
		ApiId: apiID, RouteKey: aws.String("$default"), Target: aws.String(httpIntegration(t, client, apiID, fn)),
	})
	httpStage(t, client, apiID, "$default", nil)

	const binary = "\xff\x00kumo"

	resp, body := invokeAPI(t, http.MethodPost, *apiID, "/x?tag=a&tag=b", binary, http.Header{
		"X-Multi": {"1", "2"}, "Cookie": {"a=1; b=2"}, "User-Agent": {"kumo-test"},
	})

	if cookies := resp.Header.Values("Set-Cookie"); !slices.Equal(cookies, []string{"c=3", "d=4"}) {
		t.Errorf("Set-Cookie = %q, want the cookies of the response", cookies)
	}

	var event struct {
		Cookies               []string          `json:"cookies"`
		Headers               map[string]string `json:"headers"`
		QueryStringParameters map[string]string `json:"queryStringParameters"`
		Body                  string            `json:"body"`
		IsBase64Encoded       bool              `json:"isBase64Encoded"`
		RequestContext        struct {
			AccountID    string `json:"accountId"`
			DomainName   string `json:"domainName"`
			DomainPrefix string `json:"domainPrefix"`
			Time         string `json:"time"`
			TimeEpoch    int64  `json:"timeEpoch"`
			HTTP         struct {
				SourceIP  string `json:"sourceIp"`
				UserAgent string `json:"userAgent"`
			} `json:"http"`
		} `json:"requestContext"`
	}
	if err := json.Unmarshal([]byte(body), &event); err != nil {
		t.Fatalf("decode event (%d %q): %v", resp.StatusCode, body, err)
	}

	host := *apiID + ".execute-api.localhost"
	for name, want := range map[string]string{"x-multi": "1,2", "host": host, "cookie": "", "X-Multi": ""} {
		if got := event.Headers[name]; got != want {
			t.Errorf("headers[%q] = %q, want %q", name, got, want)
		}
	}

	if !slices.Equal(event.Cookies, []string{"a=1", "b=2"}) || event.QueryStringParameters["tag"] != "a,b" {
		t.Errorf("cookies = %q, tag = %q", event.Cookies, event.QueryStringParameters["tag"])
	}

	if !event.IsBase64Encoded || event.Body != base64.StdEncoding.EncodeToString([]byte(binary)) {
		t.Errorf("body = %q, isBase64Encoded = %t", event.Body, event.IsBase64Encoded)
	}

	context := event.RequestContext
	if context.AccountID != "000000000000" || context.DomainName != host || context.DomainPrefix != *apiID {
		t.Errorf("requestContext = %+v", context)
	}

	if _, err := netip.ParseAddr(context.HTTP.SourceIP); err != nil || context.HTTP.UserAgent != "kumo-test" {
		t.Errorf("http = %+v, want an address without a port and the user agent", context.HTTP)
	}

	at := time.UnixMilli(context.TimeEpoch)
	if age := time.Since(at); age < 0 || age > time.Minute || context.Time != at.UTC().Format("02/Jan/2006:15:04:05 -0700") {
		t.Errorf("time = %q, timeEpoch = %d", context.Time, context.TimeEpoch)
	}
}

// preflight sends the request a browser makes before a cross-origin one.
func preflight(t *testing.T, apiID, path, origin string) (*http.Response, string) {
	t.Helper()

	return invokeAPI(t, http.MethodOptions, apiID, path, "", http.Header{
		"Origin": {origin}, "Access-Control-Request-Method": {http.MethodGet},
	})
}

// requireResponseHeaders fails the test unless the response has exactly these
// values, "" standing for an absent header.
func requireResponseHeaders(t *testing.T, name string, resp *http.Response, want map[string]string) {
	t.Helper()

	for header, value := range want {
		if got := strings.Join(resp.Header.Values(header), "|"); got != value {
			t.Errorf("%s: %s = %q, want %q", name, header, got, value)
		}
	}
}

// https://docs.aws.amazon.com/apigateway/latest/developerguide/http-api-cors.html
func TestExecuteAPIV2_CORS(t *testing.T) {
	client := executeAPIV2Client(t)

	var calls atomic.Int32

	fn := lambdaBackend(t, "executeapi-v2-cors", func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		// A backend's own CORS headers are ignored.
		_, _ = w.Write([]byte(`{"statusCode":200,"headers":{"Access-Control-Allow-Origin":"https://backend.example"}}`))
	})

	const origin = "https://app.example.com"

	apiID := createHTTPAPI(t, client, "executeapi-v2-cors")
	if _, err := client.UpdateApi(t.Context(), &apigatewayv2.UpdateApiInput{
		ApiId: apiID,
		CorsConfiguration: &types.Cors{
			AllowOrigins: []string{origin}, AllowMethods: []string{"GET", "POST"},
			AllowHeaders: []string{"authorization", "x-id"}, ExposeHeaders: []string{"x-id"},
			AllowCredentials: aws.Bool(true), MaxAge: aws.Int32(600),
		},
	}); err != nil {
		t.Fatalf("UpdateApi: %v", err)
	}

	httpRoute(t, client, &apigatewayv2.CreateRouteInput{
		ApiId: apiID, RouteKey: aws.String("GET /items"), Target: aws.String(httpIntegration(t, client, apiID, fn)),
	})
	httpStage(t, client, apiID, "$default", nil)

	resp, body := preflight(t, *apiID, "/items", origin)
	if resp.StatusCode != http.StatusNoContent || calls.Load() != 0 {
		t.Errorf("preflight = %d %q, %d invocations", resp.StatusCode, body, calls.Load())
	}

	requireResponseHeaders(t, "preflight", resp, map[string]string{
		"Access-Control-Allow-Origin": origin, "Access-Control-Allow-Methods": "GET,POST",
		"Access-Control-Allow-Headers": "authorization,x-id", "Access-Control-Allow-Credentials": "true",
		"Access-Control-Max-Age": "600",
	})

	resp, _ = preflight(t, *apiID, "/items", "https://other.example.com")
	requireResponseHeaders(t, "preflight of another origin", resp, map[string]string{"Access-Control-Allow-Origin": ""})

	resp, _ = invokeAPI(t, http.MethodGet, *apiID, "/items", "", http.Header{"Origin": {origin}})
	requireResponseHeaders(t, "request", resp, map[string]string{
		"Access-Control-Allow-Origin": origin, "Access-Control-Allow-Credentials": "true",
		"Access-Control-Expose-Headers": "x-id",
	})

	resp, _ = invokeAPI(t, http.MethodGet, *apiID, "/items", "", nil)
	requireResponseHeaders(t, "request without an origin", resp, map[string]string{"Access-Control-Allow-Origin": ""})
}

// A preflight goes to a route that names OPTIONS, and to one that requires
// authorization; any other is answered for the API.
func TestExecuteAPIV2_CORSPreflightRoutes(t *testing.T) {
	client := executeAPIV2Client(t)
	apiID := createHTTPAPI(t, client, "executeapi-v2-cors-routes")

	if _, err := client.UpdateApi(t.Context(), &apigatewayv2.UpdateApiInput{
		ApiId: apiID, CorsConfiguration: &types.Cors{AllowOrigins: []string{"https://*"}},
	}); err != nil {
		t.Fatalf("UpdateApi: %v", err)
	}

	authorizer, err := client.CreateAuthorizer(t.Context(), &apigatewayv2.CreateAuthorizerInput{
		ApiId: apiID, Name: aws.String("jwt"), AuthorizerType: types.AuthorizerTypeJwt,
		IdentitySource:   []string{"$request.header.Authorization"},
		JwtConfiguration: &types.JWTConfiguration{Audience: []string{"web"}, Issuer: aws.String("http://localhost/issuer")},
	})
	if err != nil {
		t.Fatalf("CreateAuthorizer: %v", err)
	}

	target := httpIntegration(t, client, apiID, lambdaBackend(t, "executeapi-v2-cors-routes", echoRouteKey))
	httpRoute(t, client, &apigatewayv2.CreateRouteInput{
		ApiId: apiID, RouteKey: aws.String("$default"), Target: aws.String(target),
		AuthorizationType: types.AuthorizationTypeJwt, AuthorizerId: authorizer.AuthorizerId,
	})
	httpStage(t, client, apiID, "$default", nil)

	if resp, body := preflight(t, *apiID, "/x", "https://app.example.com"); resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("preflight on an authorized $default = %d %q, want 401", resp.StatusCode, body)
	}

	httpRoute(t, client, &apigatewayv2.CreateRouteInput{
		ApiId: apiID, RouteKey: aws.String("OPTIONS /{proxy+}"), Target: aws.String(target),
	})

	resp, body := preflight(t, *apiID, "/x", "https://app.example.com")
	if body != "OPTIONS /{proxy+}" {
		t.Errorf("preflight with an OPTIONS route = %d %q", resp.StatusCode, body)
	}

	requireResponseHeaders(t, "OPTIONS route", resp,
		map[string]string{"Access-Control-Allow-Origin": "https://app.example.com"})
}

// echoRouteKey is a function whose response body is the route it was reached by.
func echoRouteKey(w http.ResponseWriter, r *http.Request) {
	var event struct {
		RouteKey string `json:"routeKey"`
	}

	_ = json.NewDecoder(r.Body).Decode(&event)
	_ = json.NewEncoder(w).Encode(map[string]any{"statusCode": 200, "body": event.RouteKey})
}

func TestExecuteAPIV2_Routing(t *testing.T) {
	client := executeAPIV2Client(t)
	fn := lambdaBackend(t, "executeapi-v2-routing", echoRouteKey)

	// withDefault has a catch-all route and a catch-all stage, strict neither.
	withDefault := createHTTPAPI(t, client, "executeapi-v2-default")
	strict := createHTTPAPI(t, client, "executeapi-v2-strict")

	target := httpIntegration(t, client, withDefault, fn)
	for _, key := range []string{"GET /items/{id}", "$default"} {
		httpRoute(t, client, &apigatewayv2.CreateRouteInput{
			ApiId: withDefault, RouteKey: aws.String(key), Target: aws.String(target),
		})
	}

	httpStage(t, client, withDefault, "$default", nil)
	httpStage(t, client, withDefault, "dev", nil)

	httpRoute(t, client, &apigatewayv2.CreateRouteInput{
		ApiId: strict, RouteKey: aws.String("GET /items"),
		Target: aws.String(httpIntegration(t, client, strict, fn)),
	})
	httpRoute(t, client, &apigatewayv2.CreateRouteInput{ApiId: strict, RouteKey: aws.String("GET /untargeted")})
	httpStage(t, client, strict, "dev", nil)

	for name, tt := range map[string]struct {
		apiID        *string
		target, body string
		status       int
	}{
		"named stage":      {apiID: withDefault, target: "/dev/items/1", status: 200, body: "GET /items/{id}"},
		"$default stage":   {apiID: withDefault, target: "/items/1", status: 200, body: "GET /items/{id}"},
		"$default route":   {apiID: withDefault, target: "/dev/other", status: 200, body: "$default"},
		"no such route":    {apiID: strict, target: "/dev/other", status: 404, body: `{"message":"Not Found"}` + "\n"},
		"no such stage":    {apiID: strict, target: "/items", status: 404, body: `{"message":"Not Found"}` + "\n"},
		"route, no target": {apiID: strict, target: "/dev/untargeted", status: 500},
	} {
		resp, body := invokeAPI(t, http.MethodGet, *tt.apiID, tt.target, "", nil)
		if resp.StatusCode != tt.status || (tt.body != "" && body != tt.body) {
			t.Errorf("%s: response = %d %q, want %d %q", name, resp.StatusCode, body, tt.status, tt.body)
		}
	}
}

// The path variables of a route fill the placeholders of an HTTP_PROXY URI.
// https://docs.aws.amazon.com/apigateway/latest/developerguide/http-api-develop-integrations-http.html
func TestExecuteAPIV2_HTTPProxyTarget(t *testing.T) {
	client := executeAPIV2Client(t)
	apiID := createHTTPAPI(t, client, "executeapi-v2-http")

	integration, err := client.CreateIntegration(t.Context(), &apigatewayv2.CreateIntegrationInput{
		ApiId: apiID, IntegrationType: types.IntegrationTypeHttpProxy, IntegrationMethod: aws.String("POST"),
		IntegrationUri: aws.String(echoTarget(t) + "/${stageVariables.root}/{id}/{proxy}"),
	})
	if err != nil {
		t.Fatalf("CreateIntegration: %v", err)
	}

	httpRoute(t, client, &apigatewayv2.CreateRouteInput{
		ApiId: apiID, RouteKey: aws.String("GET /files/{id}/{proxy+}"),
		Target: aws.String("integrations/" + aws.ToString(integration.IntegrationId)),
	})
	httpStage(t, client, apiID, "$default", map[string]string{"root": "base"})

	// The integration's method, not the caller's, reaches the backend.
	const want = "POST /base/7/a/b?q=1"
	if status, body := callDefaultStage(t, http.MethodGet, *apiID, "/files/7/a/b?q=1"); body != want {
		t.Errorf("reached %q (%d), want %q", body, status, want)
	}
}

// Payload format 2.0 answers 200 with any JSON a function returns without a
// statusCode, a string without its quotes; a function that fails answers 500.
// https://docs.aws.amazon.com/apigateway/latest/developerguide/http-api-develop-integrations-lambda.html
func TestExecuteAPIV2_InferredResponse(t *testing.T) {
	client := executeAPIV2Client(t)
	apiID := createHTTPAPI(t, client, "executeapi-v2-inferred")

	for path, handler := range map[string]http.HandlerFunc{
		"/text":   lambdaAnswer(`"Hello from Lambda!"`),
		"/list":   lambdaAnswer(`[1,2]`),
		"/number": lambdaAnswer(`7`),
		"/object": lambdaAnswer(`{"body":{"id":1}}`),
		"/broken": lambdaAnswer(`not JSON`),
		"/failed": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("X-Amz-Function-Error", "Unhandled")
			_, _ = w.Write([]byte(`{"errorMessage":"boom"}`))
		},
	} {
		httpRoute(t, client, &apigatewayv2.CreateRouteInput{
			ApiId: apiID, RouteKey: aws.String("GET " + path),
			Target: aws.String(httpIntegration(t, client, apiID, lambdaBackend(t, "executeapi-v2-inferred", handler))),
		})
	}

	httpStage(t, client, apiID, "$default", nil)

	for path, want := range map[string]string{
		"/text": "Hello from Lambda!", "/list": "[1,2]", "/number": "7", "/object": `{"body":{"id":1}}`,
	} {
		resp, body := invokeAPI(t, http.MethodGet, *apiID, path, "", nil)
		if contentType := resp.Header.Get("Content-Type"); resp.StatusCode != http.StatusOK || body != want ||
			contentType != "application/json" {
			t.Errorf("%s = %d %q (%s), want 200 %q as JSON", path, resp.StatusCode, body, contentType, want)
		}
	}

	for path, want := range map[string]int{"/broken": http.StatusBadGateway, "/failed": http.StatusInternalServerError} {
		if status, body := callDefaultStage(t, http.MethodGet, *apiID, path); status != want {
			t.Errorf("%s = %d %q, want %d", path, status, body, want)
		}
	}
}

// An HTTP API whose default endpoint is disabled answers nothing on it.
func TestExecuteAPIV2_DisabledEndpoint(t *testing.T) {
	client := executeAPIV2Client(t)
	apiID := createHTTPAPI(t, client, "exec-v2-disabled")

	httpRoute(t, client, &apigatewayv2.CreateRouteInput{
		ApiId: apiID, RouteKey: aws.String("GET /items"),
		Target: aws.String(httpIntegration(t, client, apiID, "exec-v2-disabled-fn")),
	})
	httpStage(t, client, apiID, "$default", nil)

	if _, err := client.UpdateApi(t.Context(), &apigatewayv2.UpdateApiInput{
		ApiId: apiID, DisableExecuteApiEndpoint: aws.Bool(true),
	}); err != nil {
		t.Fatalf("UpdateApi: %v", err)
	}

	status, body := callDefaultStage(t, http.MethodGet, *apiID, "/items")
	if status != http.StatusForbidden || !strings.Contains(body, `"Forbidden"`) {
		t.Errorf("call = %d %s, want 403 Forbidden", status, body)
	}
}

// unsignedJWT returns a token of claims without a signature, which kumo does not
// check.
func unsignedJWT(t *testing.T, claims map[string]any) string {
	t.Helper()

	payload, err := json.Marshal(claims)
	if err != nil {
		t.Fatalf("marshal claims: %v", err)
	}

	enc := base64.RawURLEncoding

	return enc.EncodeToString([]byte(`{"alg":"none"}`)) + "." + enc.EncodeToString(payload) + ".signature"
}

// A route with authorization scopes takes a token that has one of them.
func TestExecuteAPIV2_JWTScopes(t *testing.T) {
	client := executeAPIV2Client(t)
	apiID := createHTTPAPI(t, client, "executeapi-v2-jwt-scopes")

	// kumo makes no request to an issuer outside this machine.
	const issuer = "https://issuer.example.com"

	authorizer, err := client.CreateAuthorizer(t.Context(), &apigatewayv2.CreateAuthorizerInput{
		ApiId: apiID, Name: aws.String("jwt"), AuthorizerType: types.AuthorizerTypeJwt,
		IdentitySource:   []string{"$request.header.Authorization"},
		JwtConfiguration: &types.JWTConfiguration{Audience: []string{"web"}, Issuer: aws.String(issuer)},
	})
	if err != nil {
		t.Fatalf("CreateAuthorizer: %v", err)
	}

	fn := lambdaBackend(t, "executeapi-v2-jwt-scopes", lambdaAnswer(`{"statusCode":200}`))
	httpRoute(t, client, &apigatewayv2.CreateRouteInput{
		ApiId: apiID, RouteKey: aws.String("GET /me"), Target: aws.String(httpIntegration(t, client, apiID, fn)),
		AuthorizationType: types.AuthorizationTypeJwt, AuthorizerId: authorizer.AuthorizerId,
		AuthorizationScopes: []string{"admin", "read"},
	})
	httpStage(t, client, apiID, "$default", nil)

	for name, tt := range map[string]struct {
		scopes map[string]any
		want   int
	}{
		"scope":         {scopes: map[string]any{"scope": "write read"}, want: http.StatusOK},
		"scp":           {scopes: map[string]any{"scp": []string{"read"}}, want: http.StatusOK},
		"another scope": {scopes: map[string]any{"scope": "write"}, want: http.StatusForbidden},
		"no scope":      {want: http.StatusForbidden},
	} {
		claims := map[string]any{"iss": issuer, "aud": "web", "exp": int64(4102444800)}
		maps.Copy(claims, tt.scopes)

		resp, body := invokeAPI(t, http.MethodGet, *apiID, "/me", "",
			http.Header{"Authorization": {unsignedJWT(t, claims)}})
		if resp.StatusCode != tt.want {
			t.Errorf("%s = %d %q, want %d", name, resp.StatusCode, body, tt.want)
		}
	}
}

func TestExecuteAPIV2_JWTAuthorizer(t *testing.T) {
	client := executeAPIV2Client(t)

	var calls atomic.Int32

	fn := lambdaBackend(t, "executeapi-v2-jwt", func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)

		event, _ := io.ReadAll(r.Body)
		_ = json.NewEncoder(w).Encode(map[string]any{"statusCode": 200, "body": string(event)})
	})
	apiID := createHTTPAPI(t, client, "executeapi-v2-jwt")

	const issuer = "http://localhost/issuer"

	authorizer, err := client.CreateAuthorizer(context.Background(), &apigatewayv2.CreateAuthorizerInput{
		ApiId: apiID, Name: aws.String("jwt"), AuthorizerType: types.AuthorizerTypeJwt,
		IdentitySource:   []string{"$request.header.Authorization"},
		JwtConfiguration: &types.JWTConfiguration{Audience: []string{"web"}, Issuer: aws.String(issuer)},
	})
	if err != nil {
		t.Fatalf("CreateAuthorizer: %v", err)
	}

	httpRoute(t, client, &apigatewayv2.CreateRouteInput{
		ApiId: apiID, RouteKey: aws.String("GET /me"),
		Target:            aws.String(httpIntegration(t, client, apiID, fn)),
		AuthorizationType: types.AuthorizationTypeJwt, AuthorizerId: authorizer.AuthorizerId,
	})
	httpStage(t, client, apiID, "$default", nil)

	resp, body := invokeAPI(t, http.MethodGet, *apiID, "/me", "", nil)
	if resp.StatusCode != http.StatusUnauthorized || calls.Load() != 0 {
		t.Errorf("without a token: %d %q, %d invocations", resp.StatusCode, body, calls.Load())
	}

	// exp is in the year 2100: every claim reaches the function as a string.
	token := unsignedJWT(t, map[string]any{
		"iss": issuer, "aud": "web", "sub": "user-1", "scope": "read write",
		"exp": int64(4102444800), "admin": true, "groups": []string{"ops", "dev"},
	})

	resp, body = invokeAPI(t, http.MethodGet, *apiID, "/me", "", http.Header{"Authorization": {"Bearer " + token}})
	event := decodeProxyEvent(t, resp, body)
	requestContext, _ := event["requestContext"].(map[string]any)
	authorized, _ := requestContext["authorizer"].(map[string]any)
	jwt, _ := authorized["jwt"].(map[string]any)
	claims, _ := jwt["claims"].(map[string]any)

	// How API Gateway writes a list is not documented, so only its members are
	// checked.
	groups, _ := claims["groups"].(string)
	if !strings.Contains(groups, "ops") || !strings.Contains(groups, "dev") {
		t.Errorf("groups claim = %q, want a string naming ops and dev", groups)
	}

	delete(claims, "groups")

	golden.New(t).Assert(t.Name()+"_authorizer", authorized)
}
