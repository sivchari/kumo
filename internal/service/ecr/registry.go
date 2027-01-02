package ecr

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/sivchari/kumo/internal/service"
)

// registryPolicyLocked returns the policy of the registry. The caller holds the
// lock.
func (s *MemoryStorage) registryPolicyLocked() (string, error) {
	if s.RegistryPolicyText == "" {
		return "", &ServiceError{
			Code:    "RegistryPolicyNotFoundException",
			Message: fmt.Sprintf("Registry policy does not exist in the registry with id '%s'", s.accountID),
		}
	}

	return s.RegistryPolicyText, nil
}

// PutRegistryPolicy stores the policy of the registry. kumo keeps it for
// reading back and does not enforce it.
func (s *MemoryStorage) PutRegistryPolicy(_ context.Context, policyText string) error {
	if err := checkPolicyText("registry", policyText); err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	s.RegistryPolicyText = policyText

	s.saveLocked()

	return nil
}

// GetRegistryPolicy returns the policy of the registry.
func (s *MemoryStorage) GetRegistryPolicy(_ context.Context) (string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return s.registryPolicyLocked()
}

// DeleteRegistryPolicy removes the policy of the registry and returns it.
func (s *MemoryStorage) DeleteRegistryPolicy(_ context.Context) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	text, err := s.registryPolicyLocked()
	if err != nil {
		return "", err
	}

	s.RegistryPolicyText = ""

	s.saveLocked()

	return text, nil
}

// DescribeRegistry handles the DescribeRegistry API.
func (s *Service) DescribeRegistry(w http.ResponseWriter, _ *http.Request) {
	writeResponse(w, &DescribeRegistryResponse{
		RegistryID:               service.AccountID(),
		ReplicationConfiguration: ReplicationConfiguration{Rules: []struct{}{}},
	})
}

// PutRegistryPolicy handles the PutRegistryPolicy API.
func (s *Service) PutRegistryPolicy(w http.ResponseWriter, r *http.Request) {
	var req PutRegistryPolicyRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, "ValidationException", "Invalid request body", http.StatusBadRequest)

		return
	}

	if err := s.storage.PutRegistryPolicy(r.Context(), req.PolicyText); err != nil {
		handleError(w, err)

		return
	}

	writeRegistryPolicy(w, req.PolicyText)
}

// GetRegistryPolicy handles the GetRegistryPolicy API.
func (s *Service) GetRegistryPolicy(w http.ResponseWriter, r *http.Request) {
	text, err := s.storage.GetRegistryPolicy(r.Context())
	if err != nil {
		handleError(w, err)

		return
	}

	writeRegistryPolicy(w, text)
}

// DeleteRegistryPolicy handles the DeleteRegistryPolicy API.
func (s *Service) DeleteRegistryPolicy(w http.ResponseWriter, r *http.Request) {
	text, err := s.storage.DeleteRegistryPolicy(r.Context())
	if err != nil {
		handleError(w, err)

		return
	}

	writeRegistryPolicy(w, text)
}

// writeRegistryPolicy writes the response of a registry policy operation.
func writeRegistryPolicy(w http.ResponseWriter, text string) {
	writeResponse(w, &RegistryPolicyResponse{RegistryID: service.AccountID(), PolicyText: text})
}
