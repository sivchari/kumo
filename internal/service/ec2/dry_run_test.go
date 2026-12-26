package ec2

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestDispatchAction_DryRunEveryAction(t *testing.T) {
	t.Parallel()

	svc := New(NewMemoryStorage())

	for _, action := range svc.Actions() {
		form := url.Values{"Action": {action}, "DryRun": {"true"}}
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost,
			"/?Action="+action, strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

		rec := httptest.NewRecorder()
		svc.DispatchAction(rec, req)

		if rec.Code != http.StatusPreconditionFailed || !strings.Contains(rec.Body.String(), errCodeDryRunOperation) {
			t.Errorf("%s: status %d body %s, want 412 DryRunOperation", action, rec.Code, rec.Body)
		}
	}
}
