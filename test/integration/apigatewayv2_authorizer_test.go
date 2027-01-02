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
	"github.com/aws/aws-sdk-go-v2/service/apigatewayv2"
	"github.com/aws/aws-sdk-go-v2/service/apigatewayv2/types"
)

// httpAuthorizer is an HTTP API authorizer function that allows the identity
// "ann", in the simple format or as an IAM policy, and tells the backend which
// members its event had.
func httpAuthorizer(calls *atomic.Int32, simple bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)

		var event map[string]any

		_ = json.NewDecoder(r.Body).Decode(&event)

		// identitySource is a list in payload 2.0 and a string in 1.0.
		identity, arn := fmt.Sprint(event["identitySource"]), event["methodArn"]
		if list, ok := event["identitySource"].([]any); ok {
			identity, arn = strings.Trim(fmt.Sprint(list), "[]"), event["routeArn"]
		}

		if identity == "boom" || identity == "Unauthorized" {
			w.Header().Set("X-Amz-Function-Error", "Unhandled")
			_, _ = fmt.Fprintf(w, `{"errorMessage":%q}`, identity)

			return
		}

		allowed := strings.HasPrefix(identity, "ann")
		response := map[string]any{"context": map[string]any{
			"members": strings.Join(slices.Sorted(maps.Keys(event)), ","), "arn": arn,
		}}

		if simple {
			response["isAuthorized"] = allowed
		} else {
			effect := map[bool]string{true: "Allow", false: "Deny"}[allowed]
			response["principalId"] = "user"
			response["policyDocument"] = map[string]any{
				"Version":   "2012-10-17",
				"Statement": []map[string]any{{"Action": "execute-api:Invoke", "Effect": effect, "Resource": arn}},
			}
		}

		_ = json.NewEncoder(w).Encode(response)
	}
}

// customRouteAPI wires GET /items/{id} behind a CUSTOM authorizer to a function
// that answers with its event, and returns the API id.
func customRouteAPI(t *testing.T, authorizer *apigatewayv2.CreateAuthorizerInput, fn http.HandlerFunc) string {
	t.Helper()

	client := executeAPIV2Client(t)
	apiID := createHTTPAPI(t, client, "executeapi-v2-custom")

	authorizer.ApiId, authorizer.Name = apiID, aws.String("custom")
	authorizer.AuthorizerType = types.AuthorizerTypeRequest
	authorizer.AuthorizerUri = aws.String(lambdaAuthorizerURI(lambdaBackend(t, "executeapi-v2-authorizer", fn)))

	created, err := client.CreateAuthorizer(t.Context(), authorizer)
	if err != nil {
		t.Fatalf("CreateAuthorizer: %v", err)
	}

	target := httpIntegration(t, client, apiID, lambdaBackend(t, "executeapi-v2-custom", echoEvent))
	httpRoute(t, client, &apigatewayv2.CreateRouteInput{
		ApiId: apiID, RouteKey: aws.String("GET /items/{id}"), Target: aws.String(target),
		AuthorizationType: types.AuthorizationTypeCustom, AuthorizerId: created.AuthorizerId,
	})
	httpStage(t, client, apiID, "$default", nil)

	return *apiID
}

// lambdaContextOf calls GET target with the X-User header and returns the status
// and requestContext.authorizer.lambda as the backend received it.
func lambdaContextOf(t *testing.T, apiID, target, user string) (int, map[string]any) {
	t.Helper()

	header := http.Header{}
	if user != "" {
		header.Set("X-User", user)
	}

	resp, body := invokeAPI(t, http.MethodGet, apiID, target, "", header)
	if resp.StatusCode != http.StatusOK {
		return resp.StatusCode, nil
	}

	event := decodeProxyEvent(t, resp, body)
	requestContext, _ := event["requestContext"].(map[string]any)
	authorizer, _ := requestContext["authorizer"].(map[string]any)
	context, _ := authorizer["lambda"].(map[string]any)

	return resp.StatusCode, context
}

// https://docs.aws.amazon.com/apigateway/latest/developerguide/http-api-lambda-authorizer.html
func TestExecuteAPIV2_CustomAuthorizerSimple(t *testing.T) {
	calls := &atomic.Int32{}
	apiID := customRouteAPI(t, &apigatewayv2.CreateAuthorizerInput{
		IdentitySource:                 []string{"$request.header.X-User"},
		AuthorizerPayloadFormatVersion: aws.String("2.0"),
		EnableSimpleResponses:          aws.Bool(true),
	}, httpAuthorizer(calls, true))

	if status, _ := lambdaContextOf(t, apiID, "/items/7", ""); status != http.StatusUnauthorized || calls.Load() != 0 {
		t.Errorf("without identity = %d after %d invocations, want 401 after none", status, calls.Load())
	}

	for user, want := range map[string]int{
		"bob":          http.StatusForbidden,
		"boom":         http.StatusInternalServerError,
		"Unauthorized": http.StatusUnauthorized,
	} {
		if status, _ := lambdaContextOf(t, apiID, "/items/7", user); status != want {
			t.Errorf("%s = %d, want %d", user, status, want)
		}
	}

	want := map[string]any{
		"members": "headers,identitySource,pathParameters,rawPath,rawQueryString," +
			"requestContext,routeArn,routeKey,type,version",
		"arn": "arn:aws:execute-api:us-east-1:000000000000:" + apiID + "/$default/GET/items/7",
	}
	if status, got := lambdaContextOf(t, apiID, "/items/7", "ann"); !maps.Equal(got, want) {
		t.Errorf("requestContext.authorizer.lambda = %v (%d), want %v", got, status, want)
	}
}

// A payload 1.0 authorizer answers with an IAM policy, and its result is reused
// for the same identity.
func TestExecuteAPIV2_CustomAuthorizerPolicy(t *testing.T) {
	calls := &atomic.Int32{}
	apiID := customRouteAPI(t, &apigatewayv2.CreateAuthorizerInput{
		IdentitySource:                 []string{"$request.header.X-User", "$request.querystring.q"},
		AuthorizerPayloadFormatVersion: aws.String("1.0"),
		AuthorizerResultTtlInSeconds:   aws.Int32(300),
	}, httpAuthorizer(calls, false))

	want := "authorizationToken,headers,httpMethod,identitySource,methodArn,path,pathParameters," +
		"queryStringParameters,requestContext,resource,stageVariables,type,version"

	for range 2 {
		status, got := lambdaContextOf(t, apiID, "/items/7?q=1", "ann")
		if got["members"] != want || calls.Load() != 1 {
			t.Errorf("allowed = %d %v after %d invocations, want %s after 1", status, got, calls.Load(), want)
		}
	}

	if status, _ := lambdaContextOf(t, apiID, "/items/7?q=1", "bob"); status != http.StatusForbidden {
		t.Errorf("denied = %d, want 403", status)
	}

	if status, _ := lambdaContextOf(t, apiID, "/items/7", "ann"); status != http.StatusUnauthorized {
		t.Errorf("without the query parameter = %d, want 401", status)
	}
}

// Without identity sources the function decides about every request.
func TestExecuteAPIV2_CustomAuthorizerWithoutIdentitySource(t *testing.T) {
	calls := &atomic.Int32{}
	apiID := customRouteAPI(t, &apigatewayv2.CreateAuthorizerInput{
		IdentitySource:                 []string{},
		AuthorizerPayloadFormatVersion: aws.String("2.0"),
		EnableSimpleResponses:          aws.Bool(true),
	}, httpAuthorizer(calls, true))

	if status, _ := lambdaContextOf(t, apiID, "/items/7", ""); status != http.StatusForbidden || calls.Load() != 1 {
		t.Errorf("request = %d after %d invocations, want 403 after 1", status, calls.Load())
	}
}

// A payload 1.0 integration of an HTTP API receives the claims of a JWT under
// requestContext.authorizer.
func TestExecuteAPIV2_JWTClaimsInPayload1(t *testing.T) {
	client := executeAPIV2Client(t)
	apiID := createHTTPAPI(t, client, "executeapi-v2-claims")

	const issuer = "https://issuer.example.com"

	authorizer, err := client.CreateAuthorizer(t.Context(), &apigatewayv2.CreateAuthorizerInput{
		ApiId: apiID, Name: aws.String("jwt"), AuthorizerType: types.AuthorizerTypeJwt,
		IdentitySource:   []string{"$request.header.Authorization"},
		JwtConfiguration: &types.JWTConfiguration{Audience: []string{"web"}, Issuer: aws.String(issuer)},
	})
	if err != nil {
		t.Fatalf("CreateAuthorizer: %v", err)
	}

	integration, err := client.CreateIntegration(t.Context(), &apigatewayv2.CreateIntegrationInput{
		ApiId: apiID, IntegrationType: types.IntegrationTypeAwsProxy, PayloadFormatVersion: aws.String("1.0"),
		IntegrationUri: aws.String(lambdaAuthorizerURI(lambdaBackend(t, "executeapi-v2-claims", echoEvent))),
	})
	if err != nil {
		t.Fatalf("CreateIntegration: %v", err)
	}

	httpRoute(t, client, &apigatewayv2.CreateRouteInput{
		ApiId: apiID, RouteKey: aws.String("GET /me"),
		Target:            aws.String("integrations/" + aws.ToString(integration.IntegrationId)),
		AuthorizationType: types.AuthorizationTypeJwt, AuthorizerId: authorizer.AuthorizerId,
	})
	httpStage(t, client, apiID, "$default", nil)

	token := unsignedJWT(t, map[string]any{"iss": issuer, "aud": "web", "sub": "user-1", "exp": int64(4102444800)})
	resp, body := invokeAPI(t, http.MethodGet, *apiID, "/me", "", http.Header{"Authorization": {token}})
	event := decodeProxyEvent(t, resp, body)
	requestContext, _ := event["requestContext"].(map[string]any)
	authorized, _ := requestContext["authorizer"].(map[string]any)

	if claims, _ := authorized["claims"].(map[string]any); claims["sub"] != "user-1" {
		t.Errorf("requestContext.authorizer = %v, want the claims of the token", authorized)
	}
}
