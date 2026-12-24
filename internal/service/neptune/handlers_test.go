package neptune

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The SDKs refuse to send a request without an identifier, so no integration
// test can reach these answers.
func TestDispatchAction_MissingIdentifier(t *testing.T) {
	t.Parallel()

	svc := New(NewMemoryStorage())

	for _, action := range []string{
		"CreateDBCluster", "DeleteDBCluster", "ModifyDBCluster",
		"CreateDBInstance", "DeleteDBInstance", "ModifyDBInstance",
	} {
		t.Run(action, func(t *testing.T) {
			t.Parallel()

			r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/?Action="+action, strings.NewReader(""))
			w := httptest.NewRecorder()

			svc.DispatchAction(w, r)

			if body := w.Body.String(); w.Code != http.StatusBadRequest || !strings.Contains(body, "<Code>MissingParameter</Code>") {
				t.Errorf("status %d, body %s", w.Code, body)
			}
		})
	}
}
