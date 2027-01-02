package ssm

import (
	"slices"
	"strings"
)

// reservedTagPrefix starts the tag keys AWS keeps for itself.
const reservedTagPrefix = "aws:"

// checkTaggableLocked refuses a resource that cannot carry tags: only the
// parameters that exist can, since kumo has no other Systems Manager resource.
// The caller must hold the lock.
func (s *MemoryStorage) checkTaggableLocked(resourceType, resourceID string) error {
	types := []string{
		"Association", "Automation", "CloudConnector", "Document", "MaintenanceWindow", "ManagedInstance",
		"OpsItem", "OpsMetadata", resourceTypeParameter, "PatchBaseline",
	}

	if !slices.Contains(types, resourceType) {
		return &ParameterError{Type: ErrInvalidResourceType, Message: "The resource type isn't valid."}
	}

	if _, ok := s.Parameters[resourceID]; !ok || resourceType != resourceTypeParameter {
		return &ParameterError{Type: ErrInvalidResourceID, Message: "The resource ID isn't valid."}
	}

	return nil
}

// validateTagKeys refuses the tag keys a caller cannot set.
func validateTagKeys(tags []Tag) error {
	for _, tag := range tags {
		if strings.HasPrefix(strings.ToLower(tag.Key), reservedTagPrefix) {
			return invalid("Tag keys can't start with %q: %s", reservedTagPrefix, tag.Key)
		}
	}

	return nil
}
