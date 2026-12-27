package documentdb

import (
	"context"
	"fmt"
	"net/http"
	"slices"

	"github.com/sivchari/kumo/internal/service/rdsapi"
)

// ListTagsForResource handles the ListTagsForResource action.
func (s *Service) ListTagsForResource(w http.ResponseWriter, r *http.Request) {
	s.tagCall(w, r, rdsapi.ListTags)
}

// AddTagsToResource handles the AddTagsToResource action.
func (s *Service) AddTagsToResource(w http.ResponseWriter, r *http.Request) {
	s.tagCall(w, r, rdsapi.AddTags)
}

// RemoveTagsFromResource handles the RemoveTagsFromResource action.
func (s *Service) RemoveTagsFromResource(w http.ResponseWriter, r *http.Request) {
	s.tagCall(w, r, rdsapi.RemoveTags)
}

func (s *Service) tagCall(w http.ResponseWriter, r *http.Request, call rdsapi.TagCall) {
	response, err := call(r, s.storage, docdbXMLNS)
	if err != nil {
		handleError(w, err)

		return
	}

	writeXMLResponse(w, response)
}

// ListTagsForResource returns the tags of the resource identified by arn.
func (m *MemoryStorage) ListTagsForResource(_ context.Context, arn string) ([]Tag, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	tags, err := m.resourceTagsLocked(arn)
	if err != nil {
		return nil, err
	}

	return slices.Clone(*tags), nil
}

// AddTagsToResource adds tags to the resource identified by arn, replacing the
// value of tags whose key is already present.
func (m *MemoryStorage) AddTagsToResource(_ context.Context, arn string, tags []Tag) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	current, err := m.resourceTagsLocked(arn)
	if err != nil {
		return err
	}

	*current = rdsapi.MergeTags(*current, tags)

	m.saveLocked()

	return nil
}

// RemoveTagsFromResource removes the tags with the given keys from the resource
// identified by arn. Keys that are not present are ignored.
func (m *MemoryStorage) RemoveTagsFromResource(_ context.Context, arn string, keys []string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	current, err := m.resourceTagsLocked(arn)
	if err != nil {
		return err
	}

	*current = rdsapi.DeleteTags(*current, keys)

	m.saveLocked()

	return nil
}

// resourceTagsLocked returns the tag list of the resource identified by arn.
// The caller must hold m.mu.
func (m *MemoryStorage) resourceTagsLocked(arn string) (*[]Tag, error) {
	tags, err := rdsapi.ResourceTags(arn, func(resourceType, id string) (string, *[]Tag) {
		switch resourceType {
		case rdsapi.ARNTypeCluster:
			if cluster, ok := m.Clusters[rdsapi.StoredIdentifier(m.Clusters, id)]; ok {
				return cluster.DBClusterArn, &cluster.Tags
			}
		case rdsapi.ARNTypeClusterSnapshot:
			return m.ClusterSnapshots.Tags(id)
		default:
			if instance, ok := m.Instances[rdsapi.StoredIdentifier(m.Instances, id)]; ok {
				return instance.DBInstanceArn, &instance.Tags
			}
		}

		return "", nil
	})
	if err != nil {
		return nil, fmt.Errorf("failed to find tagged resource: %w", err)
	}

	return tags, nil
}
