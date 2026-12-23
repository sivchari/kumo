package autoscaling

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"
)

// Tag quotas.
const (
	maxTagsPerGroup   = 50
	maxTagsPerRequest = 25
	maxTagKeyLength   = 128
	maxTagValueLength = 256
)

// Filter names of DescribeTags.
const (
	filterGroupName         = "auto-scaling-group"
	filterTagKey            = "key"
	filterTagValue          = "value"
	filterPropagateAtLaunch = "propagate-at-launch"
)

func checkTag(tag *Tag) error {
	switch {
	case tag.Key == "":
		return required("Tags.member.Key")
	case len(tag.Key) > maxTagKeyLength || len(tag.Value) > maxTagValueLength:
		return validationError("A tag key holds at most %d and a value at most %d characters", maxTagKeyLength, maxTagValueLength)
	case strings.HasPrefix(strings.ToLower(tag.Key), "aws:"):
		return validationError("Tag keys starting with aws: are reserved")
	case tag.ResourceType != "" && tag.ResourceType != resourceTypeGroup:
		return validationError("The only supported ResourceType is %s", resourceTypeGroup)
	default:
		return nil
	}
}

// putTag adds the tag to the group, replacing the one with the same key.
func putTag(r *groupRecord, tag *Tag) error {
	if err := checkTag(tag); err != nil {
		return err
	}

	stored := *tag
	stored.ResourceID = r.Group.AutoScalingGroupName
	stored.ResourceType = resourceTypeGroup

	i, found := slices.BinarySearchFunc(r.Tags, stored.Key, func(t Tag, key string) int { return strings.Compare(t.Key, key) })
	if found {
		r.Tags[i] = stored

		return nil
	}

	if len(r.Tags) >= maxTagsPerGroup {
		return newError(codeLimitExceeded, "A group holds at most %d tags", maxTagsPerGroup)
	}

	r.Tags = slices.Insert(r.Tags, i, stored)

	return nil
}

// taggedGroupsLocked returns the groups the tags name, checking every tag
// first so that a request applies as a whole.
func (m *MemoryStorage) taggedGroupsLocked(tags []Tag) ([]*groupRecord, error) {
	if len(tags) == 0 {
		return nil, required("Tags")
	}

	if len(tags) > maxTagsPerRequest {
		return nil, validationError("A request holds at most %d tags", maxTagsPerRequest)
	}

	records := make([]*groupRecord, len(tags))

	for i := range tags {
		if tags[i].ResourceID == "" {
			return nil, required("Tags.member.ResourceId")
		}

		r, ok := m.GroupRecords[tags[i].ResourceID]
		if !ok {
			return nil, groupNotFound(tags[i].ResourceID)
		}

		if err := checkTag(&tags[i]); err != nil {
			return nil, err
		}

		records[i] = r
	}

	return records, nil
}

// CreateOrUpdateTags adds or replaces tags of groups.
func (m *MemoryStorage) CreateOrUpdateTags(_ context.Context, tags []Tag) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	records, err := m.taggedGroupsLocked(tags)
	if err != nil {
		return err
	}

	defer m.saveLocked()

	for i := range tags {
		if err := putTag(records[i], &tags[i]); err != nil {
			return err
		}
	}

	return nil
}

// DeleteTags removes tags of groups. Keys a group does not carry are ignored.
func (m *MemoryStorage) DeleteTags(_ context.Context, tags []Tag) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	records, err := m.taggedGroupsLocked(tags)
	if err != nil {
		return err
	}

	for i := range tags {
		records[i].Tags = slices.DeleteFunc(records[i].Tags, func(t Tag) bool { return t.Key == tags[i].Key })
	}

	m.saveLocked()

	return nil
}

// DescribeTags returns the tags matching every filter, ordered by group and
// key.
func (m *MemoryStorage) DescribeTags(_ context.Context, filters []Filter) ([]Tag, error) {
	for _, filter := range filters {
		if !slices.Contains([]string{filterGroupName, filterTagKey, filterTagValue, filterPropagateAtLaunch}, filter.Name) {
			return nil, validationError("Unsupported filter: %s", filter.Name)
		}
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	out := []Tag{}

	for _, name := range m.groupNamesLocked() {
		for _, tag := range m.GroupRecords[name].Tags {
			if tagMatches(&tag, filters) {
				out = append(out, tag)
			}
		}
	}

	slices.SortStableFunc(out, func(a, b Tag) int {
		return cmp.Or(strings.Compare(a.ResourceID, b.ResourceID), strings.Compare(a.Key, b.Key))
	})

	return out, nil
}

func tagMatches(tag *Tag, filters []Filter) bool {
	values := map[string]string{
		filterGroupName:         tag.ResourceID,
		filterTagKey:            tag.Key,
		filterTagValue:          tag.Value,
		filterPropagateAtLaunch: strconv.FormatBool(tag.PropagateAtLaunch),
	}

	for _, filter := range filters {
		if !slices.Contains(filter.Values, values[filter.Name]) {
			return false
		}
	}

	return true
}
