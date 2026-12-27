package ec2

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// dispatchDryRun sends the action with the DryRun value and returns the
// response.
func dispatchDryRun(t *testing.T, svc *Service, action, value string) *httptest.ResponseRecorder {
	t.Helper()

	form := url.Values{"Action": {action}, "DryRun": {value}}
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost,
		"/?Action="+action, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	rec := httptest.NewRecorder()
	svc.DispatchAction(rec, req)

	return rec
}

func TestDispatchAction_DryRunEveryAction(t *testing.T) {
	t.Parallel()

	svc := New(NewMemoryStorage())

	for _, action := range svc.Actions() {
		rec := dispatchDryRun(t, svc, action, "true")

		if rec.Code != http.StatusPreconditionFailed || !strings.Contains(rec.Body.String(), errCodeDryRunOperation) {
			t.Errorf("%s: status %d body %s, want 412 DryRunOperation", action, rec.Code, rec.Body)
		}
	}
}

func TestDispatchAction_DryRunValues(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		status int
		code   string
	}{
		"1":     {http.StatusPreconditionFailed, errCodeDryRunOperation},
		"t":     {http.StatusPreconditionFailed, errCodeDryRunOperation},
		"TRUE":  {http.StatusPreconditionFailed, errCodeDryRunOperation},
		"yes":   {http.StatusBadRequest, errInvalidParameter},
		"2":     {http.StatusBadRequest, errInvalidParameter},
		"":      {http.StatusOK, ""},
		"0":     {http.StatusOK, ""},
		"false": {http.StatusOK, ""},
		"False": {http.StatusOK, ""},
	}

	svc := New(NewMemoryStorage())

	for value, want := range tests {
		rec := dispatchDryRun(t, svc, "DescribeVpcs", value)

		if rec.Code != want.status || !strings.Contains(rec.Body.String(), want.code) {
			t.Errorf("DryRun=%q: status %d body %s, want %d %s", value, rec.Code, rec.Body, want.status, want.code)
		}
	}
}
