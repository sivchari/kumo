package route53resolver

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// No request reaches this through the in-memory storage.
func TestHandleResolverError_Unexpected(t *testing.T) {
	t.Parallel()

	w := httptest.NewRecorder()
	handleResolverError(w, errors.New("disk on fire"))

	body := w.Body.String()
	if w.Code != http.StatusBadRequest || !strings.Contains(body, `"__type":"InternalServiceErrorException"`) {
		t.Errorf("%d %s", w.Code, body)
	}

	if strings.Contains(body, "disk on fire") {
		t.Errorf("the response tells the cause: %s", body)
	}
}
