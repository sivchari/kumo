package cognito

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"strings"
	"unicode/utf8"
)

// The limits that Cognito puts on the tags of a user pool.
const (
	maxTags           = 50
	maxTagKeyLength   = 128
	maxTagValueLength = 256
)

// TagResource handles the TagResource API.
func (s *Service) TagResource(w http.ResponseWriter, r *http.Request) {
	var req TagResourceRequest
	if !decodeCognitoRequest(w, r, &req) {
		return
	}

	writeEmpty(w, s.storage.TagUserPool(r.Context(), req.ResourceArn, req.Tags))
}

// UntagResource handles the UntagResource API.
func (s *Service) UntagResource(w http.ResponseWriter, r *http.Request) {
	var req UntagResourceRequest
	if !decodeCognitoRequest(w, r, &req) {
		return
	}

	writeEmpty(w, s.storage.UntagUserPool(r.Context(), req.ResourceArn, req.TagKeys))
}

// ListTagsForResource handles the ListTagsForResource API.
func (s *Service) ListTagsForResource(w http.ResponseWriter, r *http.Request) {
	var req ListTagsForResourceRequest
	if !decodeCognitoRequest(w, r, &req) {
		return
	}

	tags, err := s.storage.UserPoolTags(r.Context(), req.ResourceArn)
	if err != nil {
		handleError(w, err)

		return
	}

	writeResponse(w, &ListTagsForResourceResponse{Tags: tags})
}

// TagUserPool adds tags to the user pool called arn, replacing the values of
// the keys it has already.
func (s *MemoryStorage) TagUserPool(_ context.Context, arn string, tags map[string]string) error {
	for key, value := range tags {
		if length := utf8.RuneCountInString(key); length == 0 || length > maxTagKeyLength {
			return invalidParameter(fmt.Sprintf("Tag keys must have 1 to %d characters", maxTagKeyLength))
		}

		if utf8.RuneCountInString(value) > maxTagValueLength {
			return invalidParameter(fmt.Sprintf("Tag values can have up to %d characters", maxTagValueLength))
		}
	}

	return s.retagUserPool(arn, func(current map[string]string) error {
		maps.Copy(current, tags)

		if len(current) > maxTags {
			return invalidParameter(fmt.Sprintf("A user pool can have as many as %d tags.", maxTags))
		}

		return nil
	})
}

// UntagUserPool removes from the user pool called arn the tags with keys, of
// which those it does not have are passed over.
func (s *MemoryStorage) UntagUserPool(_ context.Context, arn string, keys []string) error {
	return s.retagUserPool(arn, func(current map[string]string) error {
		for _, key := range keys {
			delete(current, key)
		}

		return nil
	})
}

// UserPoolTags returns the tags of the user pool called arn.
func (s *MemoryStorage) UserPoolTags(_ context.Context, arn string) (map[string]string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	pool, err := s.poolByARNLocked(arn)
	if err != nil {
		return nil, err
	}

	tags := maps.Clone(pool.Tags)
	if tags == nil {
		tags = map[string]string{}
	}

	return tags, nil
}

// retagUserPool stores what change makes of the tags of the pool called arn,
// unless it refuses.
func (s *MemoryStorage) retagUserPool(arn string, change func(tags map[string]string) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	stored, err := s.poolByARNLocked(arn)
	if err != nil {
		return err
	}

	// A response may still be being made from the stored pool.
	pool := *stored

	pool.Tags = maps.Clone(stored.Tags)
	if pool.Tags == nil {
		pool.Tags = map[string]string{}
	}

	if err := change(pool.Tags); err != nil {
		return err
	}

	s.UserPools[pool.ID] = &pool

	s.saveLocked()

	return nil
}

// poolByARNLocked returns the user pool called arn. The caller must hold s.mu.
func (s *MemoryStorage) poolByARNLocked(arn string) (*UserPool, error) {
	_, id, found := strings.Cut(arn, ":userpool/")
	if !found {
		return nil, invalidParameter("Invalid user pool ARN: " + arn)
	}

	pool, ok := s.UserPools[id]
	if !ok || buildUserPoolARN(pool) != arn {
		return nil, &ServiceError{Code: errUserPoolNotFound, Message: fmt.Sprintf("User pool %s does not exist.", id)}
	}

	return pool, nil
}
