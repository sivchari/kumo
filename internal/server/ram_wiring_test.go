package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sivchari/kumo/internal/service"
	"github.com/sivchari/kumo/internal/service/organizations"
	"github.com/sivchari/kumo/internal/service/ram"
)

// createClosedShare asks RAM for a share that refuses external principals and
// returns the status of the response.
func createClosedShare(t *testing.T, svc *ram.Service, principal string) int {
	t.Helper()

	body := `{"name":"closed","allowExternalPrincipals":false,"principals":["` + principal + `"]}`
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/createresourceshare", strings.NewReader(body))
	rec := httptest.NewRecorder()

	svc.CreateResourceShare(rec, req)

	return rec.Code
}

func TestWireRAMToOrganizations_MemberAccountIsInternal(t *testing.T) {
	t.Parallel()

	storage := organizations.NewMemoryStorage()
	ramSvc := ram.New(ram.NewMemoryStorage())

	registry := service.NewRegistry()
	registry.Register(ramSvc)
	registry.Register(organizations.New(storage))
	wireRAMToOrganizations(registry)

	if _, err := storage.CreateOrganization(t.Context(), ""); err != nil {
		t.Fatalf("CreateOrganization: %v", err)
	}

	member, err := storage.CreateAccount(t.Context(), &organizations.CreateAccountInput{
		AccountName: "member", Email: "member@example.com",
	})
	if err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}

	if got := createClosedShare(t, ramSvc, member.AccountID); got != http.StatusOK {
		t.Errorf("share with an account of the organization: status %d", got)
	}

	if got := createClosedShare(t, ramSvc, "999999999999"); got != http.StatusBadRequest {
		t.Errorf("share with an account outside the organization: status %d", got)
	}
}
