package apigateway

import (
	"maps"
	"net/http"
	"slices"
	"testing"
)

// resource returns a resource at path that defines the methods.
func resource(path string, methods ...string) *Resource {
	r := &Resource{Path: path, ResourceMethods: map[string]Method{}}
	for _, m := range methods {
		r.ResourceMethods[m] = Method{HTTPMethod: m}
	}

	return r
}

// https://docs.aws.amazon.com/apigateway/latest/developerguide/api-gateway-method-settings-method-request.html
func TestResolveExecuteTarget_Selection(t *testing.T) {
	t.Parallel()

	const (
		me  = "/users/me"
		get = http.MethodGet
	)

	resources := []*Resource{
		resource("/", get), resource("/{proxy+}", "ANY"), resource(me, get, "ANY"),
		resource("/users/{id}", get), resource("/users/{proxy+}", "ANY"),
	}
	reversed := slices.Clone(resources)
	slices.Reverse(reversed)

	for name, tt := range map[string]struct {
		method, path string
		resource     string
		served       string // "" when no method serves the request
		params       map[string]string
	}{
		"root before greedy":        {method: get, path: "/", resource: "/", served: get},
		"literal before parameters": {method: get, path: me, resource: me, served: get},
		"ANY serves the others":     {method: http.MethodPost, path: me, resource: me, served: "ANY"},
		"parameter before greedy": {
			method: get, path: "/users/7", resource: "/users/{id}", served: get,
			params: map[string]string{"id": "7"},
		},
		"method not defined": {
			method: http.MethodDelete, path: "/users/7", resource: "/users/{id}",
			params: map[string]string{"id": "7"},
		},
		"longer greedy prefix": {
			method: get, path: "/users/7/extra", resource: "/users/{proxy+}", served: "ANY",
			params: map[string]string{"proxy": "7/extra"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// The storage lists resources in no particular order.
			for _, listed := range [][]*Resource{resources, reversed} {
				got, params, ok := matchResource(listed, tt.path)
				if !ok || got.Path != tt.resource {
					t.Fatalf("matchResource(%q) = %+v, want %s", tt.path, got, tt.resource)
				}

				if !maps.Equal(params, tt.params) {
					t.Errorf("path parameters = %v, want %v", params, tt.params)
				}

				if method, _ := matchMethod(got, tt.method); method.HTTPMethod != tt.served {
					t.Errorf("matchMethod(%s) = %q, want %q", tt.method, method.HTTPMethod, tt.served)
				}
			}
		})
	}
}
