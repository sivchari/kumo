package apigatewayv2

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// A stage keeps answering when its deployment was saved by a version that did
// not store what it deployed.
func TestService_HandleExecuteAPI_DeploymentWithoutSnapshot(t *testing.T) {
	t.Parallel()

	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "reached")
	}))
	t.Cleanup(backend.Close)

	storage := NewMemoryStorage()
	if err := storage.UnmarshalJSON([]byte(`{"apis":{"a":{"api":{"apiId":"a","protocolType":"HTTP"},` +
		`"routes":{"r":{"routeId":"r","routeKey":"GET /items","target":"integrations/i"}},` +
		`"integrations":{"i":{"integrationId":"i","integrationType":"HTTP_PROXY","integrationMethod":"GET",` +
		`"integrationUri":"` + backend.URL + `","payloadFormatVersion":"1.0"}},` +
		`"deployments":{"d":{"deploymentId":"d"}},"stages":{"dev":{"stageName":"dev","deploymentId":"d"}}}}}`)); err != nil {
		t.Fatalf("UnmarshalJSON: %v", err)
	}

	answer := httptest.NewRecorder()
	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/dev/items", http.NoBody)
	New(storage).HandleExecuteAPI(answer, request, "a", "/dev/items")

	if answer.Code != http.StatusOK || answer.Body.String() != "reached" {
		t.Errorf("answer = %d %q, want what the backend says", answer.Code, answer.Body.String())
	}
}

func TestMemoryStorage_SurvivesRestart(t *testing.T) {
	t.Parallel()

	dataDir := t.TempDir()
	first := NewMemoryStorage(WithDataDir(dataDir))

	api, err := first.CreateAPI(t.Context(), &CreateAPIRequest{Name: "a", ProtocolType: "HTTP"})
	if err != nil {
		t.Fatalf("CreateAPI: %v", err)
	}

	route, err := first.CreateRoute(t.Context(), api.APIID, &CreateRouteRequest{RouteKey: rootRoute})
	if err != nil {
		t.Fatalf("CreateRoute: %v", err)
	}

	if err := first.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	second := NewMemoryStorage(WithDataDir(dataDir))

	got, err := second.GetRoute(t.Context(), api.APIID, route.RouteID)
	if err != nil {
		t.Fatalf("GetRoute: %v", err)
	}

	if got.RouteKey != route.RouteKey {
		t.Errorf("RouteKey = %q, want %q", got.RouteKey, route.RouteKey)
	}
}
