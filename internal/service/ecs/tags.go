package ecs

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	// The restrictions of Amazon ECS on the tags of a resource.
	maxTags           = 50
	maxTagKey         = 128
	maxTagValue       = 256
	reservedTagPrefix = "aws:"

	// Where the tags of a started task come from.
	propagateService    = "SERVICE"
	propagateDefinition = "TASK_DEFINITION"

	errResourceNotFound = "ResourceNotFoundException"
	msgResourceNotFound = "The specified resource was not found."
)

// TagResourceRequest represents a TagResource request.
type TagResourceRequest struct {
	ResourceArn string `json:"resourceArn"`
	Tags        []Tag  `json:"tags"`
}

// UntagResourceRequest represents an UntagResource request.
type UntagResourceRequest struct {
	ResourceArn string   `json:"resourceArn"`
	TagKeys     []string `json:"tagKeys"`
}

// ListTagsForResourceRequest represents a ListTagsForResource request.
type ListTagsForResourceRequest struct {
	ResourceArn string `json:"resourceArn"`
}

// ListTagsForResourceResponse represents a ListTagsForResource response.
type ListTagsForResourceResponse struct {
	Tags []Tag `json:"tags"`
}

// checkTags fails if one resource cannot have the tags.
func checkTags(tags []Tag) error {
	if len(tags) > maxTags {
		return &Error{Code: errInvalidParameter, Message: "A resource can have at most 50 tags."}
	}

	seen := make(map[string]bool, len(tags))

	for _, tag := range tags {
		var message string

		switch length := utf8.RuneCountInString(tag.Key); {
		case length == 0 || length > maxTagKey:
			message = "A tag key must be between 1 and 128 characters long."
		case utf8.RuneCountInString(tag.Value) > maxTagValue:
			message = "A tag value must be at most 256 characters long."
		case reservedTag(tag.Key) || reservedTag(tag.Value):
			message = "The prefix aws: is reserved for AWS use."
		case seen[tag.Key]:
			message = "Duplicate tag keys are not allowed."
		default:
			seen[tag.Key] = true

			continue
		}

		return &Error{Code: errInvalidParameter, Message: message}
	}

	return nil
}

func reservedTag(s string) bool {
	return strings.HasPrefix(strings.ToLower(s), reservedTagPrefix)
}

// mergeTags returns the tags with those given added, replacing those of the
// same key.
func mergeTags(tags, given []Tag) []Tag {
	out := slices.Clone(tags)

	for _, tag := range given {
		if i := slices.IndexFunc(out, func(t Tag) bool { return t.Key == tag.Key }); i >= 0 {
			out[i] = tag
		} else {
			out = append(out, tag)
		}
	}

	return out
}

// TagResource handles the TagResource action.
func (s *Service) TagResource(w http.ResponseWriter, r *http.Request) {
	var req TagResourceRequest
	if !readRequest(w, r, &req) {
		return
	}

	if err := checkTags(req.Tags); err != nil {
		handleECSError(w, err)

		return
	}

	err := s.storage.EditTags(r.Context(), req.ResourceArn, func(tags []Tag) ([]Tag, error) {
		merged := mergeTags(tags, req.Tags)

		return merged, checkTags(merged)
	})
	if err != nil {
		handleECSError(w, err)

		return
	}

	writeJSONResponse(w, struct{}{})
}

// UntagResource handles the UntagResource action.
func (s *Service) UntagResource(w http.ResponseWriter, r *http.Request) {
	var req UntagResourceRequest
	if !readRequest(w, r, &req) {
		return
	}

	err := s.storage.EditTags(r.Context(), req.ResourceArn, func(tags []Tag) ([]Tag, error) {
		return slices.DeleteFunc(slices.Clone(tags), func(tag Tag) bool {
			return slices.Contains(req.TagKeys, tag.Key)
		}), nil
	})
	if err != nil {
		handleECSError(w, err)

		return
	}

	writeJSONResponse(w, struct{}{})
}

// ListTagsForResource handles the ListTagsForResource action.
func (s *Service) ListTagsForResource(w http.ResponseWriter, r *http.Request) {
	var req ListTagsForResourceRequest
	if !readRequest(w, r, &req) {
		return
	}

	tags, err := s.storage.ListTags(r.Context(), req.ResourceArn)
	if err != nil {
		handleECSError(w, err)

		return
	}

	writeJSONResponse(w, ListTagsForResourceResponse{Tags: append([]Tag{}, tags...)})
}

// ListTags returns the tags of the resource of the ARN.
func (m *MemoryStorage) ListTags(_ context.Context, arn string) ([]Tag, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	tags, err := m.tagsLocked(arn, errInvalidParameter)
	if err != nil {
		return nil, err
	}

	return *tags, nil
}

// EditTags replaces the tags of the resource of the ARN with what edit returns
// for them. edit must not change the slice it is given, which responses share.
func (m *MemoryStorage) EditTags(_ context.Context, arn string, edit func([]Tag) ([]Tag, error)) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	tags, err := m.tagsLocked(arn, errResourceNotFound)
	if err != nil {
		return err
	}

	edited, err := edit(*tags)
	if err != nil {
		return err
	}

	*tags = edited

	m.saveLocked()

	return nil
}

// tagsLocked returns where the tags of the resource are kept, missing being the
// error code for a resource other than a cluster that does not exist. The caller
// must hold the lock.
func (m *MemoryStorage) tagsLocked(arn, missing string) (*[]Tag, error) {
	if cluster, ok := m.Clusters[arn]; ok {
		return &cluster.Tags, nil
	}

	if svc, ok := m.Services[arn]; ok && svc.Status != statusInactive {
		return &svc.Tags, nil
	}

	if definition, ok := m.TaskDefinitions[arn]; ok {
		return &definition.Tags, nil
	}

	if task, ok := m.Tasks[arn]; ok {
		return &task.Tags, nil
	}

	if strings.Contains(arn, ":cluster/") {
		return nil, &Error{Code: errClusterNotFound, Message: msgClusterNotFound}
	}

	return nil, &Error{Code: missing, Message: msgResourceNotFound}
}
