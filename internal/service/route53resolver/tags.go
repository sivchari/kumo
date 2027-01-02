package route53resolver

import (
	"context"
	"fmt"
	"slices"
	"unicode/utf8"
)

// The limits of tags, from the API reference.
const (
	maxARNLength = 255
	maxTagKey    = 128
	maxTagValue  = 256

	errInvalidTag = "InvalidTagException"
)

// checkTagCount checks the number of tags a request gives.
func checkTagCount(tags []Tag) error {
	if len(tags) > maxTags {
		return invalidParameter("Tags must have at most %d items", maxTags)
	}

	return nil
}

// invalidTagIndex returns the index of the first tag whose key or value is
// outside the limits, which count characters and not bytes, or -1.
func invalidTagIndex(tags []Tag) int {
	return slices.IndexFunc(tags, func(tag Tag) bool {
		return tag.Key == "" || utf8.RuneCountInString(tag.Key) > maxTagKey || utf8.RuneCountInString(tag.Value) > maxTagValue
	})
}

// checkTagRequest checks the values of a TagResource request.
func checkTagRequest(req *TagResourceRequest) error {
	if err := checkLength("ResourceArn", req.ResourceARN, 1, maxARNLength); err != nil {
		return err
	}

	if req.Tags == nil {
		return invalidParameter("Tags is required")
	}

	if err := checkTagCount(req.Tags); err != nil {
		return err
	}

	if i := invalidTagIndex(req.Tags); i >= 0 {
		return &ResolverError{Code: errInvalidTag, Message: fmt.Sprintf("Tag '%s' is not valid", req.Tags[i].Key)}
	}

	return nil
}

// checkUntagRequest checks the values of an UntagResource request.
func checkUntagRequest(req *UntagResourceRequest) error {
	if err := checkLength("ResourceArn", req.ResourceARN, 1, maxARNLength); err != nil {
		return err
	}

	if req.TagKeys == nil || len(req.TagKeys) > maxTags {
		return invalidParameter("TagKeys must have at most %d items", maxTags)
	}

	for _, key := range req.TagKeys {
		if key == "" || utf8.RuneCountInString(key) > maxTagKey {
			return invalidParameter("TagKeys must have 1 to %d characters", maxTagKey)
		}
	}

	return nil
}

// tagsLocked returns the tags of the endpoint or rule that arn names.
func (s *MemoryStorage) tagsLocked(arn string) (*[]Tag, error) {
	for _, endpoint := range s.Endpoints {
		if endpoint.ARN == arn {
			return &endpoint.Tags, nil
		}
	}

	for _, rule := range s.Rules {
		if rule.ARN == arn {
			return &rule.Tags, nil
		}
	}

	return nil, &ResolverError{
		Code:    errResourceNotFound,
		Message: fmt.Sprintf("Resource '%s' does not exist", arn),
	}
}

// ResourceTags returns the tags of the endpoint or rule that arn names.
func (s *MemoryStorage) ResourceTags(_ context.Context, arn string) ([]Tag, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	tags, err := s.tagsLocked(arn)
	if err != nil {
		return nil, err
	}

	return slices.Clone(*tags), nil
}

// TagResource adds tags to the endpoint or rule that arn names, replacing the
// value of a key it already has.
func (s *MemoryStorage) TagResource(_ context.Context, arn string, tags []Tag) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	current, err := s.tagsLocked(arn)
	if err != nil {
		return err
	}

	for _, tag := range tags {
		if i := slices.IndexFunc(*current, func(t Tag) bool { return t.Key == tag.Key }); i >= 0 {
			(*current)[i] = tag

			continue
		}

		*current = append(*current, tag)
	}

	s.saveLocked()

	return nil
}

// UntagResource removes the tags with the keys from the endpoint or rule that
// arn names. A key it does not have is not an error.
func (s *MemoryStorage) UntagResource(_ context.Context, arn string, keys []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	current, err := s.tagsLocked(arn)
	if err != nil {
		return err
	}

	*current = slices.DeleteFunc(*current, func(t Tag) bool { return slices.Contains(keys, t.Key) })

	s.saveLocked()

	return nil
}
