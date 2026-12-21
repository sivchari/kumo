package secretsmanager

import (
	"strings"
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
		if tag.Key == "" || len(tag.Key) > maxTagKeyLength {
			return newError(errInvalidParameter, "Tag keys must be between 1 and %d characters.", maxTagKeyLength)
		}

		if len(tag.Value) > maxTagValueLen {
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
