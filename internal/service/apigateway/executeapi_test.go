package apigateway

import (
	"maps"
	"net/http"
	"testing"
)

// https://docs.aws.amazon.com/apigateway/latest/developerguide/api-gateway-method-settings-method-request.html
func TestResolveExecuteTarget_Selection(t *testing.T) {
	t.Parallel()

	resource := func(path string, methods ...string) *Resource {
		r := &Resource{Path: path, ResourceMethods: map[string]Method{}}
		for _, m := range methods {
			r.ResourceMethods[m] = Method{HTTPMethod: m}
		}

		return r
	}

	const me = "/users/me"

	// matchResource is given the resources in no particular order, so every
	// case must have a single most specific resource.
	resources := []*Resource{
		resource("/{proxy+}", "ANY"),
		resource(me, "GET", "ANY"),
		resource("/users/{id}", "GET"),
	}

	for name, tt := range map[string]struct {
		method, path string
		resource     string
		served       string // "" when no method serves the request
		params       map[string]string
	}{
		"literal before parameters": {method: http.MethodGet, path: me, resource: me, served: "GET"},
		"ANY serves the others":     {method: http.MethodPost, path: me, resource: me, served: "ANY"},
		"path parameter": {
			method: http.MethodGet, path: "/users/7", resource: "/users/{id}", served: "GET",
			params: map[string]string{"id": "7"},
		},
		"method not defined": {
			method: http.MethodDelete, path: "/users/7", resource: "/users/{id}",
			params: map[string]string{"id": "7"},
		},
		"greedy takes what is longer": {
			method: http.MethodGet, path: "/users/7/extra", resource: "/{proxy+}", served: "ANY",
			params: map[string]string{"proxy": "users/7/extra"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got, params, ok := matchResource(resources, tt.path)
			if !ok || got.Path != tt.resource {
				t.Fatalf("matchResource(%q) = %+v, want %s", tt.path, got, tt.resource)
			}

			if !maps.Equal(params, tt.params) {
				t.Errorf("path parameters = %v, want %v", params, tt.params)
			}

			if method, _ := matchMethod(got, tt.method); method.HTTPMethod != tt.served {
				t.Errorf("matchMethod(%s) = %q, want %q", tt.method, method.HTTPMethod, tt.served)
			}
		})
	}
}
