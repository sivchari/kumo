package lambda

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

const policyPath = "fn/policy"

// qualified serves one request on the function "fn" with a Qualifier.
func qualified(t *testing.T, handler http.HandlerFunc, method, path, qualifier, body string) *httptest.ResponseRecorder {
	t.Helper()

	target := "/2015-03-31/functions/" + path
	if qualifier != "" {
		target += "?Qualifier=" + url.QueryEscape(qualifier)
	}

	rec := httptest.NewRecorder()
	handler(rec, httptest.NewRequestWithContext(t.Context(), method, target, strings.NewReader(body)))

	return rec
}

func TestHandlers_UnknownQualifier(t *testing.T) {
	t.Parallel()

	const permission = `{"StatementId":"s","Action":"lambda:InvokeFunction","Principal":"s3.amazonaws.com"}`

	svc := newInvokeTestService(t, "fn", "http://localhost:1")

	tests := []struct {
		name    string
		handler http.HandlerFunc
		method  string
		path    string
		body    string
	}{
		{name: "GetFunction", handler: svc.GetFunction, method: http.MethodGet, path: "fn"},
		{name: "GetFunctionConfiguration", handler: svc.GetFunctionConfiguration, method: http.MethodGet, path: "fn/configuration"},
		{name: "Invoke", handler: svc.Invoke, method: http.MethodPost, path: "fn/invocations"},
		{name: "GetPolicy", handler: svc.GetPolicy, method: http.MethodGet, path: policyPath},
		{name: "AddPermission", handler: svc.AddPermission, method: http.MethodPost, path: policyPath, body: permission},
		{name: "RemovePermission", handler: svc.RemovePermission, method: http.MethodDelete, path: "fn/policy/s"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			for _, qualifier := range []string{"1", "live"} {
				rec := qualified(t, tt.handler, tt.method, tt.path, qualifier, tt.body)

				want := "Function not found: arn:aws:lambda:us-east-1:000000000000:function:fn:" + qualifier
				if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), want) {
					t.Errorf("Qualifier=%s: %d %s, want 404 %q", qualifier, rec.Code, rec.Body, want)
				}
			}
		})
	}
}

// Lambda adds no policy to $LATEST.
func TestAddPermission_Latest(t *testing.T) {
	t.Parallel()

	const permission = `{"StatementId":"s","Action":"lambda:InvokeFunction","Principal":"s3.amazonaws.com"}`

	tests := []struct {
		name      string
		path      string
		qualifier string
	}{
		{name: "parameter", path: policyPath, qualifier: latestVersion},
		{name: "in the name", path: "fn:$LATEST/policy"},
		{name: "in an ARN", path: "arn:aws:lambda:us-east-1:000000000000:function:fn:$LATEST/policy"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc := newInvokeTestService(t, "fn", "")
			rec := qualified(t, svc.AddPermission, http.MethodPost, tt.path, tt.qualifier, permission)

			const want = "do not support adding policies for $LATEST"
			if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), want) {
				t.Errorf("AddPermission = %d %s, want 400 %q", rec.Code, rec.Body, want)
			}
		})
	}
}

// Only an unqualified DeleteFunction removes a function.
func TestDeleteFunction_Qualified(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		path      string
		qualifier string
		status    int
		message   string
		deleted   bool
	}{
		{name: "unqualified", path: "fn", status: http.StatusNoContent, deleted: true},
		{name: "latest", path: "fn", qualifier: latestVersion, status: http.StatusBadRequest, message: "without deleting the function"},
		{name: "latest in the name", path: "fn:$LATEST", status: http.StatusBadRequest, message: "without deleting the function"},
		{name: "alias", path: "fn", qualifier: "live", status: http.StatusBadRequest, message: "aliases"},
		{name: "alias in the name", path: "fn:live", status: http.StatusBadRequest, message: "aliases"},
		// Deleting a version that does not exist succeeds.
		{name: "version", path: "fn", qualifier: "1", status: http.StatusNoContent},
		{name: "version in the name", path: "fn:1", status: http.StatusNoContent},
		{name: "version in a partial ARN", path: "000000000000:function:fn:1", status: http.StatusNoContent},
		{name: "partial ARN without a version", path: "000000000000:fn", status: http.StatusNoContent, deleted: true},
		{name: "version of a missing function", path: "missing", qualifier: "1", status: http.StatusNotFound},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc := newInvokeTestService(t, "fn", "")
			rec := qualified(t, svc.DeleteFunction, http.MethodDelete, tt.path, tt.qualifier, "")

			if rec.Code != tt.status || !strings.Contains(rec.Body.String(), tt.message) {
				t.Errorf("DeleteFunction = %d %s, want %d %q", rec.Code, rec.Body, tt.status, tt.message)
			}

			_, err := svc.storage.GetFunction(t.Context(), "fn")
			if deleted := err != nil; deleted != tt.deleted {
				t.Errorf("function deleted = %v, want %v", deleted, tt.deleted)
			}
		})
	}
}
