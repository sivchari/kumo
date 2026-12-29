package iam

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"
)

const (
	maxTagsPerEntity  = 50
	maxTagKeyLength   = 128
	maxTagValueLength = 256

	tagKeyConstraint   = `Member must satisfy regular expression pattern: [\p{L}\p{Z}\p{N}_.:/=+\-@]+`
	tagValueConstraint = `Member must satisfy regular expression pattern: [\p{L}\p{Z}\p{N}_.:/=+\-@]*`

	userTagsScope = "user-tags:"
	roleTagsScope = "role-tags:"

	userTagsQuota = "UserTags"
	roleTagsQuota = "RoleTags"
)

var (
	tagKeyPattern   = regexp.MustCompile(`^[\p{L}\p{Z}\p{N}_.:/=+\-@]+$`)
	tagValuePattern = regexp.MustCompile(`^[\p{L}\p{Z}\p{N}_.:/=+\-@]*$`)
)

// tagKey returns the identity of a tag: IAM tag keys are not distinguished by case.
func tagKey(key string) string {
	return strings.ToLower(key)
}

// validateTagKey checks one tag key reported under the member name field.
func validateTagKey(field, key string) *Error {
	switch {
	case utf8.RuneCountInString(key) < 1:
		return validationFailure(field, key, "Member must have length greater than or equal to 1")
	case utf8.RuneCountInString(key) > maxTagKeyLength:
		return validationFailure(field, key, "Member must have length less than or equal to 128")
	case !tagKeyPattern.MatchString(key):
		return validationFailure(field, key, tagKeyConstraint)
	}

	return nil
}

// validateTags checks the Tags member of a tagging request: it must be
// present, hold at most 50 well-formed tags and name every key only once.
func validateTags(tags []Tag) *Error {
	if len(tags) == 0 {
		return missingParam("Tags")
	}

	if len(tags) > maxTagsPerEntity {
		return validationFailure("Tags", describeTags(tags), "Member must have length less than or equal to 50")
	}

	seen := make(map[string]struct{}, len(tags))

	for i, t := range tags {
		if err := validateTagKey(fmt.Sprintf("tags.%d.member.key", i+1), t.Key); err != nil {
			return err
		}

		switch {
		case utf8.RuneCountInString(t.Value) > maxTagValueLength:
			return validationFailure(fmt.Sprintf("tags.%d.member.value", i+1), t.Value, "Member must have length less than or equal to 256")
		case !tagValuePattern.MatchString(t.Value):
			return validationFailure(fmt.Sprintf("tags.%d.member.value", i+1), t.Value, tagValueConstraint)
		}

		if _, dup := seen[tagKey(t.Key)]; dup {
			return &Error{Code: errInvalidInput, Message: "Duplicate tag keys found. Please note that Tag keys are case insensitive."}
		}

		seen[tagKey(t.Key)] = struct{}{}
	}

	return nil
}

// validateOptionalTags checks the Tags of a request that may carry none.
func validateOptionalTags(tags []Tag) *Error {
	if len(tags) == 0 {
		return nil
	}

	return validateTags(tags)
}

// validateTagKeys checks the TagKeys member of an untagging request.
func validateTagKeys(keys []string) *Error {
	if len(keys) == 0 {
		return missingParam("TagKeys")
	}

	if len(keys) > maxTagsPerEntity {
		return validationFailure("TagKeys", fmt.Sprintf("[%s]", strings.Join(keys, ", ")), "Member must have length less than or equal to 50")
	}

	for i, k := range keys {
		if err := validateTagKey(fmt.Sprintf("tagKeys.%d.member", i+1), k); err != nil {
			return err
		}
	}

	return nil
}

// describeTags renders tags the way IAM quotes a list value in a validation message.
func describeTags(tags []Tag) string {
	parts := make([]string, len(tags))
	for i, t := range tags {
		parts[i] = fmt.Sprintf("Tag(key=%s, value=%s)", t.Key, t.Value)
	}

	return "[" + strings.Join(parts, ", ") + "]"
}

// mergeTags upserts add into existing by case-insensitive key and fails with
// LimitExceeded when the result would exceed the per-entity quota. The result
// shares nothing with existing.
func mergeTags(existing, add []Tag, quota string) ([]Tag, error) {
	merged := slices.Clone(existing)
	index := make(map[string]int, len(merged))

	for i, t := range merged {
		index[tagKey(t.Key)] = i
	}

	for _, t := range add {
		if i, ok := index[tagKey(t.Key)]; ok {
			merged[i] = t

			continue
		}

		merged = append(merged, t)
		index[tagKey(t.Key)] = len(merged) - 1
	}

	if len(merged) > maxTagsPerEntity {
		return nil, &Error{
			Code:    errLimitExceeded,
			Message: fmt.Sprintf("Cannot exceed quota for %s: %d", quota, maxTagsPerEntity),
		}
	}

	return merged, nil
}

// removeTags drops the tags named by keys (case-insensitively); keys that name
// no tag are ignored.
func removeTags(existing []Tag, keys []string) []Tag {
	drop := make(map[string]struct{}, len(keys))
	for _, k := range keys {
		drop[tagKey(k)] = struct{}{}
	}

	kept := make([]Tag, 0, len(existing))

	for _, t := range existing {
		if _, ok := drop[tagKey(t.Key)]; !ok {
			kept = append(kept, t)
		}
	}

	return kept
}

// paginateTags cuts one page out of tags, ordered by case-insensitive key.
func paginateTags(tags []Tag, scope string, page PageRequest) ([]Tag, PageInfo, error) {
	sorted := slices.Clone(tags)
	sort.Slice(sorted, func(i, j int) bool { return tagKey(sorted[i].Key) < tagKey(sorted[j].Key) })

	return paginate(sorted, func(t Tag) string { return tagKey(t.Key) }, scope, page, false)
}

// TagUser upserts tags on a user by case-insensitive key.
func (s *MemoryStorage) TagUser(_ context.Context, userName string, tags []Tag) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	_, user, err := s.userLocked(userName)
	if err != nil {
		return err
	}

	merged, err := mergeTags(user.Tags, tags, userTagsQuota)
	if err != nil {
		return err
	}

	user.Tags = merged

	s.saveLocked()

	return nil
}

// UntagUser removes the tags named by tagKeys from a user.
func (s *MemoryStorage) UntagUser(_ context.Context, userName string, tagKeys []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	_, user, err := s.userLocked(userName)
	if err != nil {
		return err
	}

	user.Tags = removeTags(user.Tags, tagKeys)

	s.saveLocked()

	return nil
}

// ListUserTags lists the tags of a user.
func (s *MemoryStorage) ListUserTags(_ context.Context, userName string, page PageRequest) ([]Tag, PageInfo, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	key, user, err := s.userLocked(userName)
	if err != nil {
		return nil, PageInfo{}, err
	}

	return paginateTags(user.Tags, userTagsScope+key, page)
}

// UntagRole removes the tags named by tagKeys from a role.
func (s *MemoryStorage) UntagRole(_ context.Context, roleName string, tagKeys []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	_, role, err := s.roleLocked(roleName)
	if err != nil {
		return err
	}

	role.Tags = removeTags(role.Tags, tagKeys)

	s.saveLocked()

	return nil
}

// ListRoleTags lists the tags of a role.
func (s *MemoryStorage) ListRoleTags(_ context.Context, roleName string, page PageRequest) ([]Tag, PageInfo, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	key, role, err := s.roleLocked(roleName)
	if err != nil {
		return nil, PageInfo{}, err
	}

	return paginateTags(role.Tags, roleTagsScope+key, page)
}
