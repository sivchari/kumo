package sesv2

import (
	"context"
	"net/http"
	"slices"
	"strings"
)

// arnFields is the number of fields of an ARN, the last being the resource.
const arnFields = 6

const queryResourceArn = "ResourceArn"

// ListTags returns the tags of the resource that arn names.
func (s *MemoryStorage) ListTags(_ context.Context, arn string) ([]Tag, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	tags, err := s.tagsOf(arn)
	if err != nil {
		return nil, err
	}

	return slices.Clone(*tags), nil
}

// UpdateTags replaces the tags of the resource that arn names with what change
// returns for them.
func (s *MemoryStorage) UpdateTags(_ context.Context, arn string, change func([]Tag) []Tag) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	tags, err := s.tagsOf(arn)
	if err != nil {
		return err
	}

	*tags = change(slices.Clone(*tags))

	s.saveLocked()

	return nil
}

// tagsOf returns the place of the tags of the identity, configuration set or
// contact list that arn names. Its region and account are not looked at. s.mu
// must be held.
func (s *MemoryStorage) tagsOf(arn string) (*[]Tag, error) {
	fields := strings.SplitN(arn, ":", arnFields)
	if len(fields) != arnFields || fields[0] != "arn" || fields[2] != "ses" {
		return nil, &IdentityError{Code: errBadRequest, Message: "Not an SES ARN: " + arn}
	}

	kind, name, _ := strings.Cut(fields[arnFields-1], "/")

	switch kind {
	case "identity":
		if identity, exists := s.EmailIdentities[name]; exists {
			return &identity.Tags, nil
		}
	case "configuration-set":
		if set, exists := s.ConfigurationSets[name]; exists {
			return &set.Tags, nil
		}
	case "contact-list":
		if list, exists := s.ContactLists[name]; exists {
			return &list.Tags, nil
		}
	default:
		return nil, &IdentityError{Code: errBadRequest, Message: "Resources of this kind have no tags: " + arn}
	}

	return nil, &IdentityError{Code: errNotFound, Message: "The resource does not exist: " + arn}
}

// ListTagsForResource handles the ListTagsForResource operation.
func (s *Service) ListTagsForResource(w http.ResponseWriter, r *http.Request) {
	tags, err := s.storage.ListTags(r.Context(), r.URL.Query().Get(queryResourceArn))
	if err != nil {
		writeStorageError(w, err)

		return
	}

	writeJSONResponse(w, ListTagsResponse{Tags: append([]Tag{}, tags...)})
}

// TagResource handles the TagResource operation. A tag replaces the one of the
// same key.
func (s *Service) TagResource(w http.ResponseWriter, r *http.Request) {
	var req TagResourceRequest
	if !readRequest(w, r, &req) {
		return
	}

	writeEmpty(w, s.storage.UpdateTags(r.Context(), req.ResourceArn, func(tags []Tag) []Tag {
		return overrideByName(tags, req.Tags, func(t Tag) string { return t.Key })
	}))
}

// UntagResource handles the UntagResource operation.
func (s *Service) UntagResource(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	keys := query["TagKeys"]

	writeEmpty(w, s.storage.UpdateTags(r.Context(), query.Get(queryResourceArn), func(tags []Tag) []Tag {
		return slices.DeleteFunc(tags, func(t Tag) bool { return slices.Contains(keys, t.Key) })
	}))
}
