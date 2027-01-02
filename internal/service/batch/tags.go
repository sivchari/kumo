package batch

import (
	"context"
	"maps"
	"strings"
)

// tagSlot is where the tags of one resource are kept.
type tagSlot struct {
	tags *map[string]string
}

// TagResource adds tags to a resource, replacing the values of keys it already has.
func (s *MemoryStorage) TagResource(_ context.Context, arn string, tags map[string]string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	slot, err := s.tagsLocked(arn)
	if err != nil {
		return err
	}

	merged := make(map[string]string, len(*slot.tags)+len(tags))
	maps.Copy(merged, *slot.tags)
	maps.Copy(merged, tags)

	if len(merged) > maxTags {
		return refuse("a resource can have at most %d tags", maxTags)
	}

	*slot.tags = merged

	s.saveLocked()

	return nil
}

// UntagResource removes tags from a resource.
func (s *MemoryStorage) UntagResource(_ context.Context, arn string, keys []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	slot, err := s.tagsLocked(arn)
	if err != nil {
		return err
	}

	for _, key := range keys {
		delete(*slot.tags, key)
	}

	s.saveLocked()

	return nil
}

// ListTagsForResource returns the tags of a resource.
func (s *MemoryStorage) ListTagsForResource(_ context.Context, arn string) (map[string]string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	slot, err := s.tagsLocked(arn)
	if err != nil {
		return nil, err
	}

	tags := make(map[string]string, len(*slot.tags))
	maps.Copy(tags, *slot.tags)

	return tags, nil
}

// tagsLocked returns where the tags of the resource arn names are kept.
func (s *MemoryStorage) tagsLocked(arn string) (tagSlot, error) {
	if !strings.HasPrefix(arn, "arn:") {
		return tagSlot{}, unknownARN(arn)
	}

	if ce, ok := s.ComputeEnvironments[resourceName(kindComputeEnvironment, arn)]; ok {
		return tagSlot{&ce.Tags}, nil
	}

	if jq, ok := s.JobQueues[resourceName(kindJobQueue, arn)]; ok {
		return tagSlot{&jq.Tags}, nil
	}

	if jd, ok := s.JobDefinitions[resourceName(kindJobDefinition, arn)]; ok {
		return tagSlot{&jd.Tags}, nil
	}

	if job, ok := s.Jobs[resourceName(kindJob, arn)]; ok {
		return tagSlot{&job.Tags}, nil
	}

	if policy, ok := s.SchedulingPolicies[resourceName(kindSchedulingPolicy, arn)]; ok {
		return tagSlot{&policy.Tags}, nil
	}

	return tagSlot{}, unknownARN(arn)
}
