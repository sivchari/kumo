//go:build integration

package integration

import (
	"encoding/json"
	"fmt"
	"net/http"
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
