package kinesis

import (
	"fmt"
	"unicode/utf8"
)

const (
	// maxStreamTags is the most tags a stream holds.
	maxStreamTags = 50

	maxTagKeyLength   = 128
	maxTagValueLength = 256
)

// checkTags refuses more than limit tags, and keys and values that are too long.
func checkTags(tags map[string]string, limit int) error {
	if len(tags) > limit {
		return &ServiceError{Code: errInvalidArgument, Message: fmt.Sprintf("At most %d tags are allowed", limit)}
	}

	for key, value := range tags {
		if !isValidTagKey(key) || utf8.RuneCountInString(value) > maxTagValueLength {
			return &ServiceError{Code: errValidation, Message: "Invalid tag"}
		}
	}

	return nil
}

func isValidTagKey(key string) bool {
	return key != "" && utf8.RuneCountInString(key) <= maxTagKeyLength
}
