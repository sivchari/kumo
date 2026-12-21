package cloudfront

import (
	"context"
	"fmt"
	"maps"
)

// TagResource adds or overwrites tags on the distribution or function
// identified by arn.
func (s *MemoryStorage) TagResource(_ context.Context, arn string, tags map[string]string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	current, err := s.resourceTagsByARNLocked(arn, true)
	if err != nil {
		return err
	}

	maps.Copy(current, tags)

	s.saveLocked()

	return nil
}

// UntagResource removes the given tag keys from the distribution or
// function identified by arn.
func (s *MemoryStorage) UntagResource(_ context.Context, arn string, keys []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	current, err := s.resourceTagsByARNLocked(arn, false)
	if err != nil {
		return err
	}

	for _, k := range keys {
		delete(current, k)
	}

	s.saveLocked()

	return nil
}

// ListTagsForResource returns a copy of the tags on the distribution or
// function identified by arn.
func (s *MemoryStorage) ListTagsForResource(_ context.Context, arn string) (map[string]string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	current, err := s.resourceTagsByARNLocked(arn, false)
	if err != nil {
		return nil, err
	}

	return maps.Clone(current), nil
}

// resourceTagsByARNLocked returns the tag map of the distribution or
// function with the given ARN. With create, a resource without tags gets an
// empty map first, so the caller must hold the write lock; otherwise the
// map may be nil and the read lock is enough.
func (s *MemoryStorage) resourceTagsByARNLocked(arn string, create bool) (map[string]string, error) {
	for _, d := range s.Distributions {
		if d.ARN == arn {
			if d.Tags == nil && create {
				d.Tags = make(map[string]string)
			}

			return d.Tags, nil
		}
	}

	for _, fn := range s.Functions {
		if fn.ARN == arn {
			if fn.Tags == nil && create {
				fn.Tags = make(map[string]string)
			}

			return fn.Tags, nil
		}
	}

	return nil, &Error{
		Code:    errNoSuchResource,
		Message: fmt.Sprintf("The resource %s does not exist", arn),
	}
}
