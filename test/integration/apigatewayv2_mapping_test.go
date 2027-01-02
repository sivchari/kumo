//go:build integration

package integration

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/apigatewayv2"
	"github.com/aws/aws-sdk-go-v2/service/apigatewayv2/types"
)

// An HTTP API changes the request it forwards and the response it returns as
// the parameter mappings of the integration say.
// https://docs.aws.amazon.com/apigateway/latest/developerguide/http-api-parameter-mapping.html
func TestExecuteAPIV2_ParameterMapping(t *testing.T) {
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)

		w.Header().Set("X-Backend", "internal")
		w.Header().Set("X-Kind", "echo")
		w.WriteHeader(http.StatusCreated)
		_, _ = fmt.Fprintf(w, "%s?%s|%s|%s|%s", r.URL.Path, r.URL.RawQuery,
			r.Header.Get("X-Who"), r.Header.Get("X-Drop"), body)
	}))
	t.Cleanup(backend.Close)

	client := executeAPIV2Client(t)
	apiID := createHTTPAPI(t, client, "executeapi-v2-mapping")

	integration, err := client.CreateIntegration(t.Context(), &apigatewayv2.CreateIntegrationInput{
		ApiId: apiID, IntegrationType: types.IntegrationTypeHttpProxy, IntegrationMethod: aws.String("ANY"),
		IntegrationUri: aws.String(backend.URL + "/base"), PayloadFormatVersion: aws.String("1.0"),
		RequestParameters: map[string]string{
			"overwrite:path":              "/pets/${request.path.id}",
			"overwrite:header.x-who":      "${request.header.x-name}-${stageVariables.env}",
			"remove:header.x-drop":        "",
			"append:querystring.count":    "$request.body.count",
			"overwrite:querystring.fixed": "yes",
			"remove:querystring.secret":   "",
		},
		ResponseParameters: map[string]map[string]string{
			"201": {
				"overwrite:statuscode":    "202",
				"remove:header.x-backend": "",
				"append:header.x-echo":    "$response.header.x-kind",
			},
		},
	})
	if err != nil {
		t.Fatalf("CreateIntegration: %v", err)
	}

	httpRoute(t, client, &apigatewayv2.CreateRouteInput{
		ApiId: apiID, RouteKey: aws.String("POST /items/{id}"),
		Target: aws.String("integrations/" + aws.ToString(integration.IntegrationId)),
	})
	httpStage(t, client, apiID, "$default", map[string]string{"env": "dev"})

	resp, body := invokeAPI(t, http.MethodPost, *apiID, "/items/7?secret=1&keep=2", `{"count":3}`,
		http.Header{"X-Name": {"ann"}, "X-Drop": {"gone"}})

	const want = `/pets/7?count=3&fixed=yes&keep=2|ann-dev||{"count":3}`
	if resp.StatusCode != http.StatusAccepted || body != want {
		t.Errorf("response = %d %q, want 202 %q", resp.StatusCode, body, want)
	}

	if resp.Header.Get("X-Backend") != "" || resp.Header.Get("X-Echo") != "echo" {
		t.Errorf("response headers = %v", resp.Header)
	}

	_, err = client.UpdateIntegration(t.Context(), &apigatewayv2.UpdateIntegrationInput{
		ApiId: apiID, IntegrationId: integration.IntegrationId,
		RequestParameters: map[string]string{"overwrite:header.Authorization": "x"},
	})
	requireAPIError(t, err, "BadRequestException")
}
