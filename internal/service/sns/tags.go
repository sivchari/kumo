package sns

import "slices"

// maxTagsPerTopic is the most tags a topic carries.
// https://docs.aws.amazon.com/sns/latest/api/API_TagResource.html
const maxTagsPerTopic = 50

const errTagLimitExceeded = "TagLimitExceeded"

// mergeTags returns existing with added laid over it, a later tag replacing an
// earlier one of the same key, and leaves existing as it was. It fails when it
// adds tags to more than a topic carries. A topic of an older data directory can
// already have more, and its tags can still be overwritten.
func mergeTags(existing, added []Tag) ([]Tag, error) {
	merged := slices.Clone(existing)

	for _, tag := range added {
		i := slices.IndexFunc(merged, func(t Tag) bool { return t.Key == tag.Key })
		if i < 0 {
			merged = append(merged, tag)

			continue
		}

		merged[i] = tag
	}

	if len(merged) > maxTagsPerTopic && len(merged) > len(existing) {
		return nil, &TopicError{Code: errTagLimitExceeded, Message: "Can't add more than 50 tags to a topic."}
	}

	return merged, nil
}
