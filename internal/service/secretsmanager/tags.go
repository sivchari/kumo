package secretsmanager

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	maxTagsPerSecret = 50
	maxTagKeyLength  = 128
	maxTagValueLen   = 256
	reservedTagKey   = "aws:"
)

// validateTags checks tags against the Secrets Manager tagging limits: at most
// 50 tags, keys of 1-128 characters without the reserved aws: prefix, values
// of up to 256 characters, and no repeated key.
func validateTags(tags []Tag) error {
	seen := make(map[string]struct{}, len(tags))

	for _, tag := range tags {
		if tag.Key == "" || utf8.RuneCountInString(tag.Key) > maxTagKeyLength {
			return newError(errInvalidParameter, "Tag keys must be between 1 and %d characters.", maxTagKeyLength)
		}

		if utf8.RuneCountInString(tag.Value) > maxTagValueLen {
			return newError(errInvalidParameter, "Tag values must be at most %d characters.", maxTagValueLen)
		}

		if strings.HasPrefix(strings.ToLower(tag.Key), reservedTagKey) {
			return newError(errInvalidParameter, "Invalid tag key %q: the %s prefix is reserved for AWS use.", tag.Key, reservedTagKey)
		}

		if _, dup := seen[tag.Key]; dup {
			return newError(errInvalidParameter, "Tag keys must be unique; %q appears more than once.", tag.Key)
		}

		seen[tag.Key] = struct{}{}
	}

	if len(tags) > maxTagsPerSecret {
		return newError(errInvalidParameter, "A secret can have at most %d tags.", maxTagsPerSecret)
	}

	return nil
}

// TagResource adds tags to a secret, replacing the value of a key that is
// already present.
func (m *MemoryStorage) TagResource(_ context.Context, secretID string, tags []Tag) error {
	if err := validateTags(tags); err != nil {
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	secret := m.findSecret(secretID)
	if secret == nil {
		return secretNotFoundError(secretID)
	}

	if secret.DeletedDate != nil {
		return errScheduledForDeletion()
	}

	merged := slices.Clone(secret.Tags)

	for _, tag := range tags {
		if i := slices.IndexFunc(merged, func(t Tag) bool { return t.Key == tag.Key }); i >= 0 {
			merged[i].Value = tag.Value

			continue
		}

		merged = append(merged, tag)
	}

	if err := validateTags(merged); err != nil {
		return err
	}

	secret.Tags = merged

	m.saveLocked()

	return nil
}

// UntagResource removes tags from a secret by key. Keys the secret does not
// have are ignored.
func (m *MemoryStorage) UntagResource(_ context.Context, secretID string, tagKeys []string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	secret := m.findSecret(secretID)
	if secret == nil {
		return secretNotFoundError(secretID)
	}

	if secret.DeletedDate != nil {
		return errScheduledForDeletion()
	}

	secret.Tags = slices.DeleteFunc(slices.Clone(secret.Tags), func(t Tag) bool {
		return slices.Contains(tagKeys, t.Key)
	})

	m.saveLocked()

	return nil
}

// TagResource handles the TagResource action.
func (s *Service) TagResource(w http.ResponseWriter, r *http.Request) {
	var req TagResourceRequest
	if !decodeRequest(w, r, &req) || !requireSecretID(w, req.SecretID) {
		return
	}

	if len(req.Tags) == 0 {
		writeSecretsManagerError(w, errInvalidParameter, "You must provide at least one tag in the Tags parameter.", http.StatusBadRequest)

		return
	}

	if err := s.storage.TagResource(r.Context(), req.SecretID, req.Tags); err != nil {
		writeStorageError(w, err)

		return
	}

	writeJSONResponse(w, struct{}{})
}

// UntagResource handles the UntagResource action.
func (s *Service) UntagResource(w http.ResponseWriter, r *http.Request) {
	var req UntagResourceRequest
	if !decodeRequest(w, r, &req) || !requireSecretID(w, req.SecretID) {
		return
	}

	if len(req.TagKeys) == 0 {
		writeSecretsManagerError(w, errInvalidParameter, "You must provide at least one key in the TagKeys parameter.", http.StatusBadRequest)

		return
	}

	for _, key := range req.TagKeys {
		if key == "" || utf8.RuneCountInString(key) > maxTagKeyLength {
			writeSecretsManagerError(w, errInvalidParameter, "Tag keys must be between 1 and 128 characters.", http.StatusBadRequest)

			return
		}
	}

	if err := s.storage.UntagResource(r.Context(), req.SecretID, req.TagKeys); err != nil {
		writeStorageError(w, err)

		return
	}

	writeJSONResponse(w, struct{}{})
}
