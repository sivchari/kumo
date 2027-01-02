package server

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/sivchari/kumo/internal/service"
	"github.com/sivchari/kumo/internal/service/batch"
	"github.com/sivchari/kumo/internal/service/securitylake"
)

// Batch and Security Lake have the same tag paths, told apart by the signing
// name of the request. An unsigned request is for neither.
func TestRegisterService_BatchAndSecurityLakeTags(t *testing.T) {
	t.Parallel()

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := &Server{router: NewRouter(logger), registry: service.NewRegistry(), logger: logger}
	srv.RegisterService(batch.New(batch.NewMemoryStorage()))
	srv.RegisterService(securitylake.New(securitylake.NewMemoryStorage()))

	path := "/v1/tags/" + url.PathEscape("arn:aws:batch:us-east-1:000000000000:job-queue/missing")

	// Only Batch refuses the tags of a resource it does not have.
	tests := []struct {
		signingName string
		wantStatus  int
		wantRefusal bool
	}{
		{"batch", http.StatusBadRequest, true},
		{"securitylake", http.StatusOK, false},
		{"", http.StatusNotFound, false},
	}

	for _, tt := range tests {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, http.NoBody)
		if tt.signingName != "" {
			req.Header.Set("Authorization", authHeader(tt.signingName))
		}

		rec := httptest.NewRecorder()
		srv.router.ServeHTTP(rec, req)

		refused := strings.Contains(rec.Body.String(), "does not exist")
		if rec.Code != tt.wantStatus || refused != tt.wantRefusal {
			t.Errorf("signed for %q: status %d, body %s", tt.signingName, rec.Code, rec.Body)
		}
	}
}
