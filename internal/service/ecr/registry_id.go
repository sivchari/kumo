package ecr

import (
	"context"
	"encoding/json"

	"github.com/sivchari/kumo/internal/service"
)

// registryTarget is what a request says of the registry that it acts on.
type registryTarget struct {
	RegistryID      string   `json:"registryId"`
	RepositoryName  string   `json:"repositoryName"`
	RepositoryNames []string `json:"repositoryNames"`
}

// readRegistryTarget returns what the body says of its registry, and nothing
// for a body that cannot be read, which is left for the handler to refuse.
func readRegistryTarget(body []byte) registryTarget {
	var target registryTarget
	if err := json.Unmarshal(body, &target); err != nil {
		return registryTarget{}
	}

	return target
}

// checkRegistryID refuses a request whose registryId is not the registry of the
// repositories that it names, as that registry does not hold them.
func (s *Service) checkRegistryID(ctx context.Context, action string, body []byte) error {
	target := readRegistryTarget(body)
	if target.RegistryID == "" {
		return nil
	}

	if action == actionCreateRepository {
		if target.RegistryID != service.AccountID() {
			return invalidParameter("registryId", "must be the registry of this account")
		}

		return nil
	}

	names := target.RepositoryNames
	if target.RepositoryName != "" {
		names = append(names, target.RepositoryName)
	}

	for _, name := range names {
		repo, err := s.storage.Repository(ctx, name)
		if err != nil || repo.RegistryID != target.RegistryID {
			return repositoryNotFound(name, target.RegistryID)
		}
	}

	return nil
}
