package apigatewayv2

import (
	"maps"
	"net/http"
	"slices"
	"testing"
)

// rootRoute is the route key of GET on the root path.
const rootRoute = "GET /"

// https://docs.aws.amazon.com/apigateway/latest/developerguide/http-api-develop-routes.html
func TestMatchRoute(t *testing.T) {
	t.Parallel()

	keys := []string{
		rootRoute, "GET /{proxy+}", "GET /pets/mine", "ANY /pets/mine", "GET /pets/{id}",
		"GET /pets/{proxy+}", "GET /{kind}/{id}/toys", "ANY /files/{proxy+}", defaultStageName,
	}

	routes := make([]*Route, 0, len(keys))
	for _, key := range keys {
		routes = append(routes, &Route{RouteKey: key})
	}

	reversed := slices.Clone(routes)
	slices.Reverse(reversed)

	for name, tt := range map[string]struct {
		method, path string
		route        string
		params       map[string]string
	}{
		"literal before parameter": {method: http.MethodGet, path: "/pets/mine", route: "GET /pets/mine"},
		"ANY serves the others":    {method: http.MethodPost, path: "/pets/mine", route: "ANY /pets/mine"},
		"root before greedy":       {method: http.MethodGet, path: "/", route: rootRoute},
		"parameter before greedy": {
			method: http.MethodGet, path: "/pets/7", route: "GET /pets/{id}",
			params: map[string]string{"id": "7"},
		},
		"longer greedy prefix": {
			method: http.MethodGet, path: "/pets/7/food", route: "GET /pets/{proxy+}",
			params: map[string]string{"proxy": "7/food"},
		},
		"full match before greedy": {
			method: http.MethodGet, path: "/pets/7/toys", route: "GET /{kind}/{id}/toys",
			params: map[string]string{"kind": "pets", "id": "7"},
		},
		"path before method": {
			method: http.MethodGet, path: "/files/a/b", route: "ANY /files/{proxy+}",
			params: map[string]string{"proxy": "a/b"},
		},
		"no such method and path": {method: http.MethodPost, path: "/cars", route: defaultStageName},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// The storage lists routes in no particular order.
			for _, listed := range [][]*Route{routes, reversed} {
				got, params, ok := matchRoute(listed, tt.method, tt.path)
				if !ok || got.RouteKey != tt.route {
					t.Fatalf("matchRoute(%s %s) = %+v, want %s", tt.method, tt.path, got, tt.route)
				}

				if !maps.Equal(params, tt.params) {
					t.Errorf("path parameters = %v, want %v", params, tt.params)
				}
			}
		})
	}
}
