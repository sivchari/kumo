package ecr

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"
)

// The limits of resource tags.
const (
	maxResourceTags   = 50
	maxTagKeyLength   = 128
	maxTagValueLength = 256
	// reservedTagKeyPrefix begins the keys that only AWS may set.
	reservedTagKeyPrefix = "aws:"
)

// checkTagKey refuses a key that a caller can neither set nor remove.
func checkTagKey(key string) error {
	if key == "" || utf8.RuneCountInString(key) > maxTagKeyLength || strings.HasPrefix(key, reservedTagKeyPrefix) {
		return &ServiceError{Code: errInvalidTagParameter, Message: "Tag parameters are invalid"}
	}

	return nil
}

// mergeTags returns the tags with the new ones set over them, leaving tags as
// it is, since readers hold it outside the lock.
func mergeTags(tags map[string]string, added []Tag) (map[string]string, error) {
	merged := make(map[string]string, len(tags)+len(added))
	maps.Copy(merged, tags)

	for _, tag := range added {
		if err := checkTagKey(tag.Key); err != nil {
			return nil, err
		}

		if utf8.RuneCountInString(tag.Value) > maxTagValueLength {
			return nil, &ServiceError{Code: errInvalidTagParameter, Message: "Tag parameters are invalid"}
		}

		merged[tag.Key] = tag.Value
	}

	if len(merged) > maxResourceTags {
		return nil, &ServiceError{Code: errTooManyTags, Message: "The number of tags exceeds the limit"}
	}

	return merged, nil
}

// repositoryByARNLocked returns the repository that the ARN names. The caller
// holds the lock.
func (s *MemoryStorage) repositoryByARNLocked(arn string) (*repositoryData, error) {
	_, name, ok := strings.Cut(arn, ":repository/")
	if !ok || !strings.HasPrefix(arn, "arn:") {
		return nil, invalidParameter("resourceArn", "must be the ARN of a repository")
	}

	rd, exists := s.Repositories[name]
	if !exists || rd.Repository.RepositoryArn != arn {
		return nil, repositoryNotFound(name, s.accountID)
	}

	return rd, nil
}

// ListTagsForResource returns the tags of a repository, ordered by key.
func (s *MemoryStorage) ListTagsForResource(_ context.Context, arn string) ([]Tag, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	rd, err := s.repositoryByARNLocked(arn)
	if err != nil {
		return nil, err
	}

	tags := make([]Tag, 0, len(rd.Repository.Tags))
	for _, key := range slices.Sorted(maps.Keys(rd.Repository.Tags)) {
		tags = append(tags, Tag{Key: key, Value: rd.Repository.Tags[key]})
	}

	return tags, nil
}

// TagResource sets tags on a repository, keeping those it does not name.
func (s *MemoryStorage) TagResource(_ context.Context, arn string, tags []Tag) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	rd, err := s.repositoryByARNLocked(arn)
	if err != nil {
		return err
	}

	merged, err := mergeTags(rd.Repository.Tags, tags)
	if err != nil {
		return err
	}

	s.setTagsLocked(rd, merged)

	return nil
}

// UntagResource removes the tags with the keys from a repository.
func (s *MemoryStorage) UntagResource(_ context.Context, arn string, keys []string) error {
	for _, key := range keys {
		if err := checkTagKey(key); err != nil {
			return err
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	rd, err := s.repositoryByARNLocked(arn)
	if err != nil {
		return err
	}

	tags := maps.Clone(rd.Repository.Tags)
	for _, key := range keys {
		delete(tags, key)
	}

	s.setTagsLocked(rd, tags)

	return nil
}

// setTagsLocked replaces the tags of a repository. The caller holds the lock.
func (s *MemoryStorage) setTagsLocked(rd *repositoryData, tags map[string]string) {
	updated := *rd.Repository
	updated.Tags = tags
	rd.Repository = &updated

	s.saveLocked()
}

// ListTagsForResource handles the ListTagsForResource API.
func (s *Service) ListTagsForResource(w http.ResponseWriter, r *http.Request) {
	var req ListTagsForResourceRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, "ValidationException", "Invalid request body", http.StatusBadRequest)

		return
	}

	tags, err := s.storage.ListTagsForResource(r.Context(), req.ResourceArn)
	if err != nil {
		handleError(w, err)

		return
	}

	writeResponse(w, &ListTagsForResourceResponse{Tags: tags})
}

// TagResource handles the TagResource API.
func (s *Service) TagResource(w http.ResponseWriter, r *http.Request) {
	var req TagResourceRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, "ValidationException", "Invalid request body", http.StatusBadRequest)

		return
	}

	if req.Tags == nil {
		handleError(w, invalidParameter("tags", "must not be null"))

		return
	}

	if err := s.storage.TagResource(r.Context(), req.ResourceArn, req.Tags); err != nil {
		handleError(w, err)

		return
	}

	writeResponse(w, struct{}{})
}

// UntagResource handles the UntagResource API.
func (s *Service) UntagResource(w http.ResponseWriter, r *http.Request) {
	var req UntagResourceRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, "ValidationException", "Invalid request body", http.StatusBadRequest)

		return
	}

	if req.TagKeys == nil {
		handleError(w, invalidParameter("tagKeys", "must not be null"))

		return
	}

	if err := s.storage.UntagResource(r.Context(), req.ResourceArn, req.TagKeys); err != nil {
		handleError(w, err)

		return
	}

	writeResponse(w, struct{}{})
}
