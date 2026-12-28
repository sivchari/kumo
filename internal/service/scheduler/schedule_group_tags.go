package scheduler

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"regexp"
	"slices"
)

// taggableARNPattern matches the ARN of a schedule group, the only resource of
// Scheduler that takes tags.
var taggableARNPattern = regexp.MustCompile(`^arn:aws[a-z-]*:scheduler:[^:]*:[^:]*:schedule-group/[0-9a-zA-Z_.-]+$`)

// ListTagsForResource handles the ListTagsForResource API.
func (s *Service) ListTagsForResource(w http.ResponseWriter, r *http.Request) {
	arn := r.PathValue("arn")
	if !taggableARNPattern.MatchString(arn) {
		handleError(w, invalidParam("ResourceArn", arn))

		return
	}

	tags, err := s.storage.ListTagsForResource(r.Context(), arn)
	if err != nil {
		handleError(w, err)

		return
	}

	writeResponse(w, &ListTagsForResourceResponse{Tags: tags})
}

// TagResource handles the TagResource API.
func (s *Service) TagResource(w http.ResponseWriter, r *http.Request) {
	arn := r.PathValue("arn")
	if !taggableARNPattern.MatchString(arn) {
		handleError(w, invalidParam("ResourceArn", arn))

		return
	}

	var req TagResourceRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Tags == nil {
		writeError(w, errValidationException, "Tags is required", http.StatusBadRequest)

		return
	}

	if err := s.storage.TagResource(r.Context(), arn, req.Tags); err != nil {
		handleError(w, err)

		return
	}

	writeResponse(w, struct{}{})
}

// UntagResource handles the UntagResource API.
func (s *Service) UntagResource(w http.ResponseWriter, r *http.Request) {
	arn := r.PathValue("arn")
	if !taggableARNPattern.MatchString(arn) {
		handleError(w, invalidParam("ResourceArn", arn))

		return
	}

	query := r.URL.Query()
	if !query.Has("TagKeys") {
		writeError(w, errValidationException, "TagKeys is required", http.StatusBadRequest)

		return
	}

	if err := s.storage.UntagResource(r.Context(), arn, query["TagKeys"]); err != nil {
		handleError(w, err)

		return
	}

	writeResponse(w, struct{}{})
}

// ListTagsForResource returns the tags of the schedule group arn, ordered by key.
func (m *MemoryStorage) ListTagsForResource(_ context.Context, arn string) ([]Tag, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	group, err := m.groupByARNLocked(arn)
	if err != nil {
		return nil, err
	}

	tags := make([]Tag, 0, len(group.Tags))
	for _, key := range slices.Sorted(maps.Keys(group.Tags)) {
		tags = append(tags, Tag{Key: key, Value: group.Tags[key]})
	}

	return tags, nil
}

// TagResource adds tags to the schedule group arn, replacing the values of the
// keys that it has.
func (m *MemoryStorage) TagResource(_ context.Context, arn string, tags []Tag) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	group, err := m.groupByARNLocked(arn)
	if err != nil {
		return err
	}

	if group.Tags == nil {
		group.Tags = make(map[string]string, len(tags))
	}

	maps.Copy(group.Tags, tagMap(tags))
	m.saveLocked()

	return nil
}

// UntagResource removes the tags of the schedule group arn that keys names.
func (m *MemoryStorage) UntagResource(_ context.Context, arn string, keys []string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	group, err := m.groupByARNLocked(arn)
	if err != nil {
		return err
	}

	for _, key := range keys {
		delete(group.Tags, key)
	}

	m.saveLocked()

	return nil
}

func (m *MemoryStorage) groupByARNLocked(arn string) (*ScheduleGroup, error) {
	for _, group := range m.ScheduleGroups {
		if group.ARN == arn {
			return group, nil
		}
	}

	return nil, &Error{Code: errResourceNotFound, Message: "ScheduleGroup not found: " + arn}
}

func tagMap(tags []Tag) map[string]string {
	values := make(map[string]string, len(tags))
	for _, tag := range tags {
		values[tag.Key] = tag.Value
	}

	return values
}
