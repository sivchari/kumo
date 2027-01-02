//go:build integration

package integration

import "testing"

// The commands send the flags they are given.
func TestAPIGateway_CLI(t *testing.T) {
	name := uniqueName("cli-rest")
	created := decodeCLIJSON(t, runCLI(t, "apigateway", "create-rest-api",
		"--name", name, "--description", "from the CLI"))

	id, _ := created["Id"].(string)
	t.Cleanup(func() {
		_, _, _ = runCLIExpectError(t, "apigateway", "delete-rest-api", "--rest-api-id", id)
	})

	got := decodeCLIJSON(t, runCLI(t, "apigateway", "get-rest-api", "--rest-api-id", id))
	if got["Name"] != name || got["Description"] != "from the CLI" {
		t.Errorf("get-rest-api = %v", got)
	}
}

func TestAPIGatewayV2_CLI(t *testing.T) {
	created := decodeCLIJSON(t, runCLI(t, "apigatewayv2", "create-api",
		"--name", uniqueName("cli-websocket"), "--protocol-type", "WEBSOCKET"))

	id, _ := created["ApiId"].(string)
	t.Cleanup(func() {
		_, _, _ = runCLIExpectError(t, "apigatewayv2", "delete-api", "--api-id", id)
	})

	if created["ProtocolType"] != "WEBSOCKET" {
		t.Errorf("create-api = %v, want a WEBSOCKET API", created)
	}

	integration := decodeCLIJSON(t, runCLI(t, "apigatewayv2", "create-integration",
		"--api-id", id, "--integration-type", "MOCK"))
	integrationID, _ := integration["IntegrationId"].(string)
	target := "integrations/" + integrationID

	route := decodeCLIJSON(t, runCLI(t, "apigatewayv2", "create-route",
		"--api-id", id, "--route-key", "$default", "--target", target))
	if route["Target"] != target {
		t.Errorf("create-route = %v, want its target", route)
	}
}
