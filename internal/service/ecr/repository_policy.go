package ecr

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"unicode/utf8"
)

// maxPolicyLength is the most characters of a repository or registry policy.
const maxPolicyLength = 10240

// policyStatement holds the members of a statement of a policy by name, which
// IAM takes in this case only.
type policyStatement map[string]json.RawMessage

// isComplete reports whether the statement says what it allows or denies, and
// to whom.
func (s policyStatement) isComplete() bool {
	var effect string

	return json.Unmarshal(s["Effect"], &effect) == nil && (effect == "Allow" || effect == "Deny") &&
		(s["Action"] != nil || s["NotAction"] != nil) &&
		(s["Principal"] != nil || s["NotPrincipal"] != nil)
}

// policyStatements returns the statements of a policy, whose Statement is one
// statement or a list of them.
func policyStatements(text string) ([]policyStatement, bool) {
	var policy map[string]json.RawMessage
	if json.Unmarshal([]byte(text), &policy) != nil {
		return nil, false
	}

	var statements []policyStatement
	if json.Unmarshal(policy["Statement"], &statements) == nil {
		return statements, len(statements) > 0
	}

	var statement policyStatement
	if json.Unmarshal(policy["Statement"], &statement) != nil {
		return nil, false
	}

	return []policyStatement{statement}, true
}

// checkPolicyText refuses a text that is not a policy of the repository or
// registry that kind names.
func checkPolicyText(kind, text string) error {
	invalid := invalidParameter("PolicyText", fmt.Sprintf("Invalid %s policy provided", kind))

	statements, ok := policyStatements(text)
	if !ok || utf8.RuneCountInString(text) > maxPolicyLength {
		return invalid
	}

	for _, statement := range statements {
		if !statement.isComplete() {
			return invalid
		}
	}

	return nil
}

// SetRepositoryPolicy stores the policy of a repository. kumo keeps it for
// reading back and does not enforce it.
func (s *MemoryStorage) SetRepositoryPolicy(_ context.Context, repositoryName, policyText string) (*Repository, error) {
	if err := checkPolicyText("repository", policyText); err != nil {
		return nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	rd, err := s.repositoryLocked(repositoryName)
	if err != nil {
		return nil, err
	}

	rd.RepositoryPolicyText = policyText

	s.saveLocked()

	return rd.Repository, nil
}

// repositoryWithAccessPolicyLocked returns the named repository if it has a
// repository policy. The caller holds the lock.
func (s *MemoryStorage) repositoryWithAccessPolicyLocked(name string) (*repositoryData, error) {
	rd, err := s.repositoryLocked(name)
	if err != nil {
		return nil, err
	}

	if rd.RepositoryPolicyText == "" {
		return nil, &ServiceError{
			Code: "RepositoryPolicyNotFoundException",
			Message: fmt.Sprintf("Repository policy does not exist for the repository with name '%s' "+
				"in the registry with id '%s'", name, rd.Repository.RegistryID),
		}
	}

	return rd, nil
}

// GetRepositoryPolicy returns a repository and its policy.
func (s *MemoryStorage) GetRepositoryPolicy(_ context.Context, repositoryName string) (*Repository, string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	rd, err := s.repositoryWithAccessPolicyLocked(repositoryName)
	if err != nil {
		return nil, "", err
	}

	return rd.Repository, rd.RepositoryPolicyText, nil
}

// DeleteRepositoryPolicy removes the policy of a repository and returns it.
func (s *MemoryStorage) DeleteRepositoryPolicy(_ context.Context, repositoryName string) (*Repository, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	rd, err := s.repositoryWithAccessPolicyLocked(repositoryName)
	if err != nil {
		return nil, "", err
	}

	text := rd.RepositoryPolicyText
	rd.RepositoryPolicyText = ""

	s.saveLocked()

	return rd.Repository, text, nil
}

// SetRepositoryPolicy handles the SetRepositoryPolicy API.
func (s *Service) SetRepositoryPolicy(w http.ResponseWriter, r *http.Request) {
	var req SetRepositoryPolicyRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, "ValidationException", "Invalid request body", http.StatusBadRequest)

		return
	}

	repo, err := s.storage.SetRepositoryPolicy(r.Context(), req.RepositoryName, req.PolicyText)
	if err != nil {
		handleError(w, err)

		return
	}

	writeRepositoryPolicy(w, repo, req.PolicyText)
}

// GetRepositoryPolicy handles the GetRepositoryPolicy API.
func (s *Service) GetRepositoryPolicy(w http.ResponseWriter, r *http.Request) {
	var req RepositoryPolicyRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, "ValidationException", "Invalid request body", http.StatusBadRequest)

		return
	}

	repo, text, err := s.storage.GetRepositoryPolicy(r.Context(), req.RepositoryName)
	if err != nil {
		handleError(w, err)

		return
	}

	writeRepositoryPolicy(w, repo, text)
}

// DeleteRepositoryPolicy handles the DeleteRepositoryPolicy API.
func (s *Service) DeleteRepositoryPolicy(w http.ResponseWriter, r *http.Request) {
	var req RepositoryPolicyRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, "ValidationException", "Invalid request body", http.StatusBadRequest)

		return
	}

	repo, text, err := s.storage.DeleteRepositoryPolicy(r.Context(), req.RepositoryName)
	if err != nil {
		handleError(w, err)

		return
	}

	writeRepositoryPolicy(w, repo, text)
}

// writeRepositoryPolicy writes the response of a repository policy operation.
func writeRepositoryPolicy(w http.ResponseWriter, repo *Repository, text string) {
	writeResponse(w, &RepositoryPolicyResponse{
		RegistryID:     repo.RegistryID,
		RepositoryName: repo.RepositoryName,
		PolicyText:     text,
	})
}
