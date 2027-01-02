package apigatewayv2

import (
	"maps"
	"net/http"
	"testing"
)

// https://docs.aws.amazon.com/apigateway/latest/developerguide/http-api-develop-routes.html
func TestMatchRoute(t *testing.T) {
	t.Parallel()

	// The routes come in no particular order, so every case must have a single
	// most specific route.
	keys := []string{"GET /pets/mine", "GET /pets/{id}", "ANY /files/{proxy+}", defaultStageName}

	routes := make([]*Route, 0, len(keys))
	for _, key := range keys {
		routes = append(routes, &Route{RouteKey: key})
	}

	for name, tt := range map[string]struct {
		method, path string
		route        string
		params       map[string]string
	}{
		"literal before parameter": {method: http.MethodGet, path: "/pets/mine", route: "GET /pets/mine"},
		"path parameter": {
			method: http.MethodGet, path: "/pets/7", route: "GET /pets/{id}",
			params: map[string]string{"id": "7"},
		},
		"ANY and greedy": {
			method: http.MethodPut, path: "/files/a/b", route: "ANY /files/{proxy+}",
			params: map[string]string{"proxy": "a/b"},
		},
		"another method":  {method: http.MethodPost, path: "/pets/7", route: defaultStageName},
		"longer than any": {method: http.MethodGet, path: "/pets/7/toys", route: defaultStageName},
		"no such path":    {method: http.MethodGet, path: "/cars", route: defaultStageName},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got, params, ok := matchRoute(routes, tt.method, tt.path)
			if !ok || got.RouteKey != tt.route {
				t.Fatalf("matchRoute(%s %s) = %+v, want %s", tt.method, tt.path, got, tt.route)
			}

			if !maps.Equal(params, tt.params) {
				t.Errorf("path parameters = %v, want %v", params, tt.params)
			}
		})
	}
}
