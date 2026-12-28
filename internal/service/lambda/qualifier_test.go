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
		{name: "GetFunctionConfiguration", handler: svc.GetFunctionConfiguration, method: http.MethodGet, path: "fn/configuration"},
		{name: "AddPermission", handler: svc.AddPermission, method: http.MethodPost, path: policyPath, body: permission},
		{name: "RemovePermission", handler: svc.RemovePermission, method: http.MethodDelete, path: "fn/policy/s"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			rec := qualified(t, tt.handler, tt.method, tt.path, "live", tt.body)

			const want = "Function not found: arn:aws:lambda:us-east-1:000000000000:function:fn:live"
			if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), want) {
				t.Errorf("%d %s, want 404 %q", rec.Code, rec.Body, want)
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
	}{
		{name: "latest", path: "fn", qualifier: latestVersion, status: http.StatusBadRequest, message: "without deleting the function"},
		{name: "alias", path: "fn", qualifier: "live", status: http.StatusBadRequest, message: "aliases"},
		// Deleting a version that does not exist succeeds.
		{name: "version in a partial ARN", path: "000000000000:function:fn:1", status: http.StatusNoContent},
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

			if _, err := svc.storage.GetFunction(t.Context(), "fn"); err != nil {
				t.Errorf("the function is gone: %v", err)
			}
		})
	}
}
