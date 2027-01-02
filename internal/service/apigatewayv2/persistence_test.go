package apigatewayv2

import "testing"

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
