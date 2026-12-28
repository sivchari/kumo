package s3

import (
	"errors"
	"net/http"
	"net/url"
	"unicode/utf16"
)

// The limits of an object's tag set. S3 counts the characters in UTF-16.
// See https://docs.aws.amazon.com/AmazonS3/latest/userguide/object-tagging.html
const (
	maxObjectTags    = 10
	maxTagKeyChars   = 128
	maxTagValueChars = 256
)

// msgDuplicateTagKey is the InvalidTag message S3 returns for a repeated key.
const msgDuplicateTagKey = "Cannot provide multiple Tags with the same key"

// tagError is a tag set S3 refuses.
type tagError struct{ code, message string }

func (e *tagError) Error() string { return e.message }

// The codes and messages follow aws/aws-emulator; the API reference lists none
// of them.
var (
	errDuplicateTagKey = &tagError{errCodeInvalidTag, msgDuplicateTagKey}
	errTaggingHeader   = &tagError{
		errCodeInvalidArgument,
		"The header 'x-amz-tagging' shall be encoded as UTF-8 then URLEncoded URL query parameters without tag name duplicates.",
	}
	errTooManyTags = &tagError{"BadRequest", "Object tags cannot be greater than 10"}
	errTagKey      = &tagError{errCodeInvalidTag, "The TagKey you have provided is invalid"}
	errTagValue    = &tagError{errCodeInvalidTag, "The TagValue you have provided is invalid"}
)

// checkObjectTags reports whether an object may carry the tags.
func checkObjectTags(tags map[string]string) error {
	if len(tags) > maxObjectTags {
		return errTooManyTags
	}

	for key, value := range tags {
		if key == "" || utf16Len(key) > maxTagKeyChars {
			return errTagKey
		}

		if utf16Len(value) > maxTagValueChars {
			return errTagValue
		}
	}

	return nil
}

func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		n += utf16.RuneLen(r)
	}

	return n
}

// parseTaggingHeader parses the x-amz-tagging header value, a URL query string
// such as "key1=value1&key2=value2", into the tags of an object.
func parseTaggingHeader(raw string) (map[string]string, error) {
	values, err := url.ParseQuery(raw)
	if err != nil || values.Has("") {
		return nil, errTaggingHeader
	}

	tags := make(map[string]string, len(values))

	for key, value := range values {
		if len(value) > 1 {
			return nil, errDuplicateTagKey
		}

		tags[key] = value[0]
	}

	if err := checkObjectTags(tags); err != nil {
		return nil, err
	}

	return tags, nil
}

// objectTagMap converts a TagSet into the tags of an object.
func objectTagMap(tagList []Tag) (map[string]string, error) {
	tags, err := tagMap(tagList)
	if err != nil {
		return nil, err
	}

	if err := checkObjectTags(tags); err != nil {
		return nil, err
	}

	return tags, nil
}

// writeTagError answers a request whose tags were refused.
func writeTagError(w http.ResponseWriter, r *http.Request, err error) {
	var refused *tagError
	if !errors.As(err, &refused) {
		refused = &tagError{errCodeInvalidArgument, err.Error()}
	}

	writeS3Error(w, r, refused.code, refused.message, http.StatusBadRequest)
}
