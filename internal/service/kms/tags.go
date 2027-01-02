package kms

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// Tag limits of the AWS KMS API reference and developer guide.
const (
	maxTagsPerKey     = 50
	maxTagKeyLength   = 128
	maxTagValueLength = 256
	reservedTagPrefix = "aws:"
)

// checkTags rejects tags that cannot be added to a key already carrying
// existing.
func checkTags(existing map[string]string, tags []Tag) error {
	added := make(map[string]bool, len(tags))
	total := len(existing)

	for _, tag := range tags {
		if length := utf8.RuneCountInString(tag.TagKey); length < 1 || length > maxTagKeyLength {
			return invalidTagLength("TagKey", 1, maxTagKeyLength)
		}

		if utf8.RuneCountInString(tag.TagValue) > maxTagValueLength {
			return invalidTagLength("TagValue", 0, maxTagValueLength)
		}

		if strings.HasPrefix(strings.ToLower(tag.TagKey), reservedTagPrefix) {
			return &ServiceError{Code: errTag, Message: "Tags beginning with " + reservedTagPrefix + " are reserved."}
		}

		if added[tag.TagKey] {
			return &ServiceError{Code: errTag, Message: "Duplicate tag keys."}
		}

		added[tag.TagKey] = true

		if _, ok := existing[tag.TagKey]; !ok {
			total++
		}
	}

	if total > maxTagsPerKey {
		return &ServiceError{Code: errLimitExceeded, Message: fmt.Sprintf("A KMS key can have no more than %d tags.", maxTagsPerKey)}
	}

	return nil
}

// invalidTagLength is the refusal of a tag key or value of the wrong length.
func invalidTagLength(member string, minLength, maxLength int) error {
	return &ServiceError{Code: errValidation, Message: fmt.Sprintf("1 validation error detected: %s must have length between %d and %d.", member, minLength, maxLength)}
}
