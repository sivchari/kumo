package kinesis

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"unicode/utf8"
)

const (
	// maxStreamTags is the most tags a stream holds, and the most that one
	// request creates or removes.
	maxStreamTags = 50
	// maxAddedTags is the most tags one request may add to those of a stream.
	maxAddedTags = 200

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

// AddTagsToStream adds tags to a stream, replacing the values of keys that it
// already has.
func (s *MemoryStorage) AddTagsToStream(_ context.Context, streamName string, tags map[string]string) error {
	if err := checkTags(tags, maxAddedTags); err != nil {
		return err
	}

	return s.updateStream(streamName, func(sd *StreamData) error {
		merged, err := mergeTags(sd.Tags, tags)
		if err != nil {
			return err
		}

		sd.Tags = merged

		return nil
	})
}

// mergeTags returns the current tags with the added ones.
func mergeTags(current, added map[string]string) (map[string]string, error) {
	if len(added) == 0 {
		return nil, &ServiceError{Code: errValidation, Message: "Tags must not be empty"}
	}

	merged := make(map[string]string, len(current)+len(added))
	maps.Copy(merged, current)
	maps.Copy(merged, added)

	return merged, checkTags(merged, maxStreamTags)
}

// RemoveTagsFromStream removes tags from a stream. A key that the stream does
// not have is ignored.
func (s *MemoryStorage) RemoveTagsFromStream(_ context.Context, streamName string, keys []string) error {
	if err := checkTagKeys(keys); err != nil {
		return err
	}

	return s.updateStream(streamName, func(sd *StreamData) error {
		for _, key := range keys {
			delete(sd.Tags, key)
		}

		return nil
	})
}

// checkTagKeys refuses no keys, more than a resource holds tags, and a key that
// is none.
func checkTagKeys(keys []string) error {
	invalid := slices.ContainsFunc(keys, func(key string) bool { return !isValidTagKey(key) })
	if len(keys) == 0 || len(keys) > maxStreamTags || invalid {
		return &ServiceError{Code: errValidation, Message: "Invalid TagKeys"}
	}

	return nil
}

// StreamTags returns a copy of the tags of a stream.
func (s *MemoryStorage) StreamTags(_ context.Context, streamName string) (map[string]string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	sd, err := s.streamLocked(streamName)
	if err != nil {
		return nil, err
	}

	return maps.Clone(sd.Tags), nil
}

// sortedTags returns the tags whose keys sort after the given one, in the order
// of their keys.
func sortedTags(tags map[string]string, after string) []Tag {
	sorted := make([]Tag, 0, len(tags))

	for _, key := range slices.Sorted(maps.Keys(tags)) {
		if key > after {
			sorted = append(sorted, Tag{Key: key, Value: tags[key]})
		}
	}

	return sorted
}

// AddTagsToStream handles the AddTagsToStream API.
func (s *Service) AddTagsToStream(w http.ResponseWriter, r *http.Request) {
	serve(w, r, s.addTagsToStream)
}

func (s *Service) addTagsToStream(ctx context.Context, req *AddTagsToStreamRequest) (*EmptyResponse, error) {
	name, err := resolveStreamName(req.StreamName, req.StreamARN)
	if err != nil {
		return nil, err
	}

	return done(s.storage.AddTagsToStream(ctx, name, req.Tags))
}

// RemoveTagsFromStream handles the RemoveTagsFromStream API.
func (s *Service) RemoveTagsFromStream(w http.ResponseWriter, r *http.Request) {
	serve(w, r, s.removeTagsFromStream)
}

func (s *Service) removeTagsFromStream(ctx context.Context, req *RemoveTagsFromStreamRequest) (*EmptyResponse, error) {
	name, err := resolveStreamName(req.StreamName, req.StreamARN)
	if err != nil {
		return nil, err
	}

	return done(s.storage.RemoveTagsFromStream(ctx, name, req.TagKeys))
}

// ListTagsForStream handles the ListTagsForStream API.
func (s *Service) ListTagsForStream(w http.ResponseWriter, r *http.Request) {
	serve(w, r, s.listTagsForStream)
}

func (s *Service) listTagsForStream(ctx context.Context, req *ListTagsForStreamRequest) (*ListTagsForStreamResponse, error) {
	name, err := resolveStreamName(req.StreamName, req.StreamARN)
	if err != nil {
		return nil, err
	}

	limit := maxStreamTags
	if req.Limit != nil {
		limit = int(*req.Limit)
	}

	if limit < 1 || limit > maxStreamTags {
		return nil, &ServiceError{Code: errValidation, Message: fmt.Sprintf("Limit must be between 1 and %d", maxStreamTags)}
	}

	tags, err := s.storage.StreamTags(ctx, name)
	if err != nil {
		return nil, fmt.Errorf("failed to list tags: %w", err)
	}

	sorted := sortedTags(tags, req.ExclusiveStartTagKey)
	end := min(limit, len(sorted))

	return &ListTagsForStreamResponse{Tags: sorted[:end], HasMoreTags: end < len(sorted)}, nil
}

// TagResource handles the TagResource API.
func (s *Service) TagResource(w http.ResponseWriter, r *http.Request) {
	serve(w, r, s.tagResource)
}

func (s *Service) tagResource(ctx context.Context, req *TagResourceRequest) (*EmptyResponse, error) {
	ref, err := resolveResource(req.ResourceARN)
	if err != nil {
		return nil, err
	}

	return done(s.storage.TagResource(ctx, ref, req.Tags))
}

// UntagResource handles the UntagResource API.
func (s *Service) UntagResource(w http.ResponseWriter, r *http.Request) {
	serve(w, r, s.untagResource)
}

func (s *Service) untagResource(ctx context.Context, req *UntagResourceRequest) (*EmptyResponse, error) {
	ref, err := resolveResource(req.ResourceARN)
	if err != nil {
		return nil, err
	}

	return done(s.storage.UntagResource(ctx, ref, req.TagKeys))
}

// ListTagsForResource handles the ListTagsForResource API.
func (s *Service) ListTagsForResource(w http.ResponseWriter, r *http.Request) {
	serve(w, r, s.listTagsForResource)
}

func (s *Service) listTagsForResource(ctx context.Context, req *ListTagsForResourceRequest) (*ListTagsForResourceResponse, error) {
	ref, err := resolveResource(req.ResourceARN)
	if err != nil {
		return nil, err
	}

	tags, err := s.storage.ResourceTags(ctx, ref)
	if err != nil {
		return nil, fmt.Errorf("failed to list tags: %w", err)
	}

	return &ListTagsForResourceResponse{Tags: sortedTags(tags, "")}, nil
}
