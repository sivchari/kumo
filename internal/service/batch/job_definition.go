package batch

import (
	"context"
	"fmt"
	"slices"
)

// RegisterJobDefinition registers a new revision of a job definition.
func (s *MemoryStorage) RegisterJobDefinition(_ context.Context, input *RegisterJobDefinitionInput) (*JobDefinition, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	revision := s.JobDefRevisions[input.JobDefinitionName] + 1
	s.JobDefRevisions[input.JobDefinitionName] = revision

	key := fmt.Sprintf("%s:%d", input.JobDefinitionName, revision)

	jd := &JobDefinition{
		ConsumableResourceProperties: input.ConsumableResourceProperties,
		ContainerProperties:          input.ContainerProperties,
		EcsProperties:                input.EcsProperties,
		EksProperties:                input.EksProperties,
		JobDefinitionARN:             resourceARN(kindJobDefinition, key),
		JobDefinitionName:            input.JobDefinitionName,
		NodeProperties:               input.NodeProperties,
		Parameters:                   input.Parameters,
		PlatformCapabilities:         input.PlatformCapabilities,
		PropagateTags:                input.PropagateTags,
		RetryStrategy:                input.RetryStrategy,
		Revision:                     revision,
		SchedulingPriority:           input.SchedulingPriority,
		Status:                       jobDefStatusActive,
		Tags:                         input.Tags,
		Timeout:                      input.Timeout,
		Type:                         input.Type,
	}

	s.JobDefinitions[key] = jd

	s.saveLocked()

	return deepCopy[*JobDefinition](jd)
}

// DeregisterJobDefinition makes a revision, named as name:revision or by ARN, inactive.
func (s *MemoryStorage) DeregisterJobDefinition(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	jd, exists := s.JobDefinitions[resourceName(kindJobDefinition, id)]
	if !exists {
		return notExist(kindJobDefinition, id)
	}

	jd.Status = jobDefStatusInactive

	s.saveLocked()

	return nil
}

// DescribeJobDefinitions describes the revisions that match every filter that is set.
func (s *MemoryStorage) DescribeJobDefinitions(_ context.Context, ids []string, name, status string) ([]JobDefinition, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	selected := slices.DeleteFunc(selectByName(s.JobDefinitions, kindJobDefinition, ids), func(jd *JobDefinition) bool {
		return name != "" && jd.JobDefinitionName != name || status != "" && jd.Status != status
	})

	return deepCopy[[]JobDefinition](selected)
}
