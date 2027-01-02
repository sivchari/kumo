//go:build integration

package integration

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/apigateway"
	"github.com/aws/aws-sdk-go-v2/service/apigateway/types"
)

// lambdaAuthorizerURI builds the REST-form Lambda URI API Gateway requires for
// an authorizerUri or an AWS_PROXY integration uri.
func lambdaAuthorizerURI(fn string) string {
	return fmt.Sprintf(
		"arn:aws:apigateway:us-east-1:lambda:path/2015-03-31/functions/"+
			"arn:aws:lambda:us-east-1:000000000000:function:%s/invocations",
		fn,
	)
}

// policyAuthorizer is an authorizer function that does what the Authorization
// header names, and counts its invocations. Any header it does not know is
// allowed.
func policyAuthorizer(calls *atomic.Int32) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)

		var event struct {
			Headers   map[string]string `json:"headers"`
			MethodArn string            `json:"methodArn"`
		}

		_ = json.NewDecoder(r.Body).Decode(&event)

		effect := "Allow"

		switch auth := event.Headers["Authorization"]; auth {
		case "deny":
			effect = "Deny"
		case "Unauthorized", "boom":
			w.Header().Set("X-Amz-Function-Error", "Unhandled")
			_, _ = fmt.Fprintf(w, `{"errorMessage":%q}`, auth)

			return
		}

		_ = json.NewEncoder(w).Encode(map[string]any{
			"principalId": "user",
			"policyDocument": map[string]any{
				"Version": "2012-10-17",
				"Statement": []map[string]any{
					{"Action": "execute-api:Invoke", "Effect": effect, "Resource": event.MethodArn},
				},
			},
		})
	}
}

// buildAuthorizerAPI wires GET /items behind a REQUEST authorizer caching its
// results for resultTTL seconds, and returns the API id and the number of times
// the authorizer has run.
func buildAuthorizerAPI(t *testing.T, client *apigateway.Client, resultTTL int32) (string, *atomic.Int32) {
	t.Helper()

	calls := &atomic.Int32{}
	authFn := lambdaBackend(t, "authorizer", policyAuthorizer(calls))
	backendFn := lambdaBackend(t, "authorizer-backend", lambdaAnswer(`{"statusCode":200,"body":"reached-backend"}`))

	api := createRestAPI(t, client, "authorizer-api")
	items := childResource(t, client, api.Id, rootResourceID(t, client, api.Id), "items")

	authorizer, err := client.CreateAuthorizer(t.Context(), &apigateway.CreateAuthorizerInput{
		RestApiId:                    api.Id,
		Name:                         aws.String("req-authorizer"),
		Type:                         types.AuthorizerTypeRequest,
		AuthorizerUri:                aws.String(lambdaAuthorizerURI(authFn)),
		IdentitySource:               aws.String("method.request.header.Authorization"),
		AuthorizerResultTtlInSeconds: aws.Int32(resultTTL),
	})
	if err != nil {
		t.Fatalf("CreateAuthorizer: %v", err)
	}

	if _, err := client.PutMethod(t.Context(), &apigateway.PutMethodInput{
		RestApiId: api.Id, ResourceId: items, HttpMethod: aws.String(http.MethodGet),
		AuthorizationType: aws.String("CUSTOM"), AuthorizerId: authorizer.Id,
	}); err != nil {
		t.Fatalf("PutMethod: %v", err)
	}

	if _, err := client.PutIntegration(t.Context(), &apigateway.PutIntegrationInput{
		RestApiId: api.Id, ResourceId: items, HttpMethod: aws.String(http.MethodGet),
		Type: types.IntegrationTypeAwsProxy, IntegrationHttpMethod: aws.String(http.MethodPost),
		Uri: aws.String(lambdaAuthorizerURI(backendFn)),
	}); err != nil {
		t.Fatalf("PutIntegration: %v", err)
	}

	if _, err := client.CreateDeployment(t.Context(), &apigateway.CreateDeploymentInput{
		RestApiId: api.Id, StageName: aws.String("dev"),
	}); err != nil {
		t.Fatalf("CreateDeployment: %v", err)
	}

	return aws.ToString(api.Id), calls
}

// callWithAuthorization calls GET /dev/items with auth as the Authorization
// header, or without one when auth is empty.
func callWithAuthorization(t *testing.T, apiID, auth string) (int, string) {
	t.Helper()

	header := http.Header{}
	if auth != "" {
		header.Set("Authorization", auth)
	}

	resp, body := invokeAPI(t, http.MethodGet, apiID, "/dev/items", "", header)

	return resp.StatusCode, body
}

// A stage keeps the authorizers it was deployed with until it is deployed
// again.
// https://docs.aws.amazon.com/apigateway/latest/developerguide/updating-api.html
func TestExecuteAPIAuthorizer_ServesDeployed(t *testing.T) {
	client := executeAPIClient(t)
	apiID, _ := buildAuthorizerAPI(t, client, 0)
	denyFn := lambdaBackend(t, "authorizer-deny", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-Amz-Function-Error", "Unhandled")
		_, _ = w.Write([]byte(`{"errorMessage":"Unauthorized"}`))
	})

	authorizers, err := client.GetAuthorizers(t.Context(), &apigateway.GetAuthorizersInput{
		RestApiId: aws.String(apiID),
	})
	if err != nil {
		t.Fatalf("GetAuthorizers: %v", err)
	}

	if _, err := client.UpdateAuthorizer(t.Context(), &apigateway.UpdateAuthorizerInput{
		RestApiId: aws.String(apiID), AuthorizerId: authorizers.Items[0].Id,
		PatchOperations: []types.PatchOperation{replaceOp("/authorizerUri", lambdaAuthorizerURI(denyFn))},
	}); err != nil {
		t.Fatalf("UpdateAuthorizer: %v", err)
	}

	if status, body := callWithAuthorization(t, apiID, "allow"); status != http.StatusOK {
		t.Errorf("before deploying = %d %q, want 200", status, body)
	}

	deployStage(t, client, aws.String(apiID))

	if status, body := callWithAuthorization(t, apiID, "allow"); status != http.StatusUnauthorized {
		t.Errorf("after deploying = %d %q, want 401", status, body)
	}
}

// https://docs.aws.amazon.com/apigateway/latest/developerguide/apigateway-use-lambda-authorizer.html
func TestExecuteAPIAuthorizer(t *testing.T) {
	apiID, calls := buildAuthorizerAPI(t, executeAPIClient(t), 0)

	for _, tc := range []struct {
		auth   string
		status int
	}{
		{"allow", http.StatusOK},
		// With a TTL of 0 the same caller is asked about again.
		{"allow", http.StatusOK},
		{"deny", http.StatusForbidden},
		{"Unauthorized", http.StatusUnauthorized},
		{"boom", http.StatusInternalServerError},
		{"", http.StatusUnauthorized},
	} {
		status, body := callWithAuthorization(t, apiID, tc.auth)
		if status != tc.status || (status == http.StatusOK) != (body == "reached-backend") {
			t.Errorf("Authorization %q: status = %d, want %d (body=%q)", tc.auth, status, tc.status, body)
		}
	}

	// The request without an identity source never reaches the authorizer.
	if n := calls.Load(); n != 5 {
		t.Errorf("authorizer invoked %d times, want 5", n)
	}
}

// authorizedAPI wires GET /items/{id}, authorized by authorizer under
// authorizationType, to a function that answers with its event, deploys it to
// the dev stage and returns the API id.
func authorizedAPI(
	t *testing.T, client *apigateway.Client, authorizationType string, scopes []string,
	authorizer *apigateway.CreateAuthorizerInput,
) string {
	t.Helper()

	api := createRestAPI(t, client, "authorized-api")
	items := childResource(t, client, api.Id, rootResourceID(t, client, api.Id), "items")
	item := childResource(t, client, api.Id, aws.ToString(items), "{id}")

	authorizer.RestApiId, authorizer.Name = api.Id, aws.String("authorizer")

	created, err := client.CreateAuthorizer(t.Context(), authorizer)
	if err != nil {
		t.Fatalf("CreateAuthorizer: %v", err)
	}

	if _, err := client.PutMethod(t.Context(), &apigateway.PutMethodInput{
		RestApiId: api.Id, ResourceId: item, HttpMethod: aws.String(http.MethodGet),
		AuthorizationType: aws.String(authorizationType), AuthorizerId: created.Id, AuthorizationScopes: scopes,
	}); err != nil {
		t.Fatalf("PutMethod: %v", err)
	}

	if _, err := client.PutIntegration(t.Context(), &apigateway.PutIntegrationInput{
		RestApiId: api.Id, ResourceId: item, HttpMethod: aws.String(http.MethodGet),
		Type: types.IntegrationTypeAwsProxy, IntegrationHttpMethod: aws.String(http.MethodPost),
		Uri: aws.String(lambdaAuthorizerURI(lambdaBackend(t, "authorized-backend", echoEvent))),
	}); err != nil {
		t.Fatalf("PutIntegration: %v", err)
	}

	if _, err := client.CreateDeployment(t.Context(), &apigateway.CreateDeploymentInput{
		RestApiId: api.Id, StageName: aws.String("dev"),
	}); err != nil {
		t.Fatalf("CreateDeployment: %v", err)
	}

	return aws.ToString(api.Id)
}

// authorizerContextOf calls GET /dev/items/7 with auth as the Authorization
// header and returns the requestContext.authorizer the backend received, or nil
// and the status when the call was refused.
func authorizerContextOf(t *testing.T, apiID, auth string) (int, map[string]any) {
	t.Helper()

	header := http.Header{}
	if auth != "" {
		header.Set("Authorization", auth)
	}

	resp, body := invokeAPI(t, http.MethodGet, apiID, "/dev/items/7", "", header)
	if resp.StatusCode != http.StatusOK {
		return resp.StatusCode, nil
	}

	event := decodeProxyEvent(t, resp, body)
	requestContext, _ := event["requestContext"].(map[string]any)
	authorizer, _ := requestContext["authorizer"].(map[string]any)

	return resp.StatusCode, authorizer
}

// contextAuthorizer is a function that allows the caller its Authorization
// header names, and hands the backend context about it.
func contextAuthorizer(w http.ResponseWriter, r *http.Request) {
	var event struct {
		Headers   map[string]string `json:"headers"`
		MethodArn string            `json:"methodArn"`
		Path      string            `json:"path"`
	}

	_ = json.NewDecoder(r.Body).Decode(&event)

	context := map[string]any{"path": event.Path, "arn": event.MethodArn, "count": 3, "admin": true}
	if event.Headers["Authorization"] == "nested" {
		context["groups"] = []string{"a"}
	}

	_ = json.NewEncoder(w).Encode(map[string]any{
		"principalId": event.Headers["Authorization"],
		"context":     context,
		"policyDocument": map[string]any{
			"Version": "2012-10-17",
			"Statement": []map[string]any{
				{"Action": "execute-api:Invoke", "Effect": "Allow", "Resource": event.MethodArn},
			},
		},
	})
}

// The backend receives who the authorizer said the caller is, its context values
// as strings; a context holding a list is a broken authorizer.
// https://docs.aws.amazon.com/apigateway/latest/developerguide/api-gateway-lambda-authorizer-output.html
func TestExecuteAPIAuthorizer_Context(t *testing.T) {
	client := executeAPIClient(t)
	apiID := authorizedAPI(t, client, "CUSTOM", nil, &apigateway.CreateAuthorizerInput{
		Type:                         types.AuthorizerTypeRequest,
		AuthorizerUri:                aws.String(lambdaAuthorizerURI(lambdaBackend(t, "context-authorizer", contextAuthorizer))),
		IdentitySource:               aws.String("method.request.header.Authorization"),
		AuthorizerResultTtlInSeconds: aws.Int32(300),
	})

	// The method ARN names the path that was called, not the resource template.
	arn := "arn:aws:execute-api:us-east-1:000000000000:" + apiID + "/dev/GET/items/7"
	want := map[string]any{"principalId": "ann", "path": "/items/7", "arn": arn, "count": "3", "admin": "true"}

	// The second answer comes from the cache.
	for range 2 {
		if status, got := authorizerContextOf(t, apiID, "ann"); !maps.Equal(got, want) {
			t.Errorf("requestContext.authorizer = %v (%d), want %v", got, status, want)
		}
	}

	if status, got := authorizerContextOf(t, apiID, "nested"); status != http.StatusInternalServerError {
		t.Errorf("context with a list = %d %v, want 500", status, got)
	}
}

// tokenAuthorizer is an authorizer function that allows the token "Bearer good"
// and tells the backend which members its event had.
func tokenAuthorizer(calls *atomic.Int32) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)

		var event map[string]string

		_ = json.NewDecoder(r.Body).Decode(&event)

		effect := "Deny"
		if event["authorizationToken"] == "Bearer good" {
			effect = "Allow"
		}

		_ = json.NewEncoder(w).Encode(map[string]any{
			"principalId": event["type"],
			"context":     map[string]any{"members": strings.Join(slices.Sorted(maps.Keys(event)), ",")},
			"policyDocument": map[string]any{
				"Version": "2012-10-17",
				"Statement": []map[string]any{
					{"Action": "execute-api:Invoke", "Effect": effect, "Resource": event["methodArn"]},
				},
			},
		})
	}
}

// https://docs.aws.amazon.com/apigateway/latest/developerguide/api-gateway-lambda-authorizer-input.html
func TestExecuteAPIAuthorizer_Token(t *testing.T) {
	client := executeAPIClient(t)
	calls := &atomic.Int32{}
	apiID := authorizedAPI(t, client, "CUSTOM", nil, &apigateway.CreateAuthorizerInput{
		Type:                         types.AuthorizerTypeToken,
		AuthorizerUri:                aws.String(lambdaAuthorizerURI(lambdaBackend(t, "token-authorizer", tokenAuthorizer(calls)))),
		IdentitySource:               aws.String("method.request.header.Authorization"),
		IdentityValidationExpression: aws.String("Bearer [a-z]+"),
		AuthorizerResultTtlInSeconds: aws.Int32(0),
	})

	// The function is not invoked for a token that is missing or that does not
	// match the validation expression.
	for auth, want := range map[string]int{"": http.StatusUnauthorized, "Basic good": http.StatusUnauthorized} {
		if status, _ := authorizerContextOf(t, apiID, auth); status != want || calls.Load() != 0 {
			t.Errorf("%q = %d after %d invocations, want %d after none", auth, status, calls.Load(), want)
		}
	}

	if status, _ := authorizerContextOf(t, apiID, "Bearer bad"); status != http.StatusForbidden {
		t.Errorf("a denied token = %d, want 403", status)
	}

	want := map[string]any{"principalId": "TOKEN", "members": "authorizationToken,methodArn,type"}
	if status, got := authorizerContextOf(t, apiID, "Bearer good"); !maps.Equal(got, want) {
		t.Errorf("requestContext.authorizer = %v (%d), want %v", got, status, want)
	}

	listed, err := client.GetAuthorizers(t.Context(), &apigateway.GetAuthorizersInput{RestApiId: aws.String(apiID)})
	if err != nil {
		t.Fatalf("GetAuthorizers: %v", err)
	}

	if len(listed.Items) != 1 || aws.ToString(listed.Items[0].IdentityValidationExpression) != "Bearer [a-z]+" {
		t.Errorf("authorizers = %+v, want the validation expression", listed.Items)
	}
}

// A result is reused for the caller it was made for, and for no other.
func TestExecuteAPIAuthorizer_ResultCaching(t *testing.T) {
	apiID, calls := buildAuthorizerAPI(t, executeAPIClient(t), 300)

	for range 3 {
		if status, body := callWithAuthorization(t, apiID, "allow"); status != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body=%q)", status, body)
		}
	}

	if status, body := callWithAuthorization(t, apiID, "deny"); status != http.StatusForbidden {
		t.Errorf("another caller: status = %d, want 403 (body=%q)", status, body)
	}

	if n := calls.Load(); n != 2 {
		t.Errorf("authorizer invoked %d times for two callers, want 2", n)
	}
}
