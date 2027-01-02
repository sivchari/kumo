package kinesis

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"regexp"
)

// consumerARNPattern is the form of a consumer ARN, capturing the ARN of its
// stream and the consumer name.
var consumerARNPattern = regexp.MustCompile(`^(arn:aws[a-z-]*:kinesis:[a-z0-9-]+:[0-9]{12}:stream/[a-zA-Z0-9_.-]{1,128})/consumer/([a-zA-Z0-9_.-]{1,128}):[0-9]+$`)

// resourceRef names a stream, or one of its consumers.
type resourceRef struct {
	stream string
	// consumer and consumerARN are empty for a stream. A consumer named by its
	// stream and name has no ARN here.
	consumer    string
	consumerARN string
}

// resolveConsumer returns the consumer that a request names by its ARN, or by
// the ARN of its stream and its name. What a request names beyond that must
// agree.
func resolveConsumer(streamARN, consumerName, consumerARN string) (resourceRef, error) {
	ref := resourceRef{consumer: consumerName, consumerARN: consumerARN}

	if consumerARN != "" {
		match := consumerARNPattern.FindStringSubmatch(consumerARN)
		if len(match) == 0 || (consumerName != "" && consumerName != match[2]) || (streamARN != "" && streamARN != match[1]) {
			return resourceRef{}, &ServiceError{Code: errInvalidArgument, Message: "Invalid ConsumerARN: " + consumerARN}
		}

		streamARN, ref.consumer = match[1], match[2]
	}

	if streamARN == "" || ref.consumer == "" {
		return resourceRef{}, &ServiceError{
			Code:    errInvalidArgument,
			Message: "Either ConsumerARN, or StreamARN and ConsumerName, are required",
		}
	}

	var err error

	ref.stream, err = resolveStreamName("", streamARN)

	return ref, err
}

// resolveResource returns the stream or consumer that a resource ARN names.
func resolveResource(arn string) (resourceRef, error) {
	if consumerARNPattern.MatchString(arn) {
		return resolveConsumer("", "", arn)
	}

	name, err := resolveStreamName("", arn)

	return resourceRef{stream: name}, err
}

// resourceFields points at the tags and the policy of a resource.
type resourceFields struct {
	tags   *map[string]string
	policy *string
}

// resourceLocked returns where the tags and the policy of a resource are.
func (s *MemoryStorage) resourceLocked(ref resourceRef) (resourceFields, error) {
	if ref.consumer != "" {
		_, consumer, err := s.consumerLocked(ref)
		if err != nil {
			return resourceFields{}, err
		}

		return resourceFields{tags: &consumer.Tags, policy: &consumer.Policy}, nil
	}

	sd, err := s.streamLocked(ref.stream)
	if err != nil {
		return resourceFields{}, err
	}

	return resourceFields{tags: &sd.Tags, policy: &sd.Policy}, nil
}

// updateResource applies a change to the tags or the policy of a resource and
// persists it. A change that returns an error must leave them as they were.
func (s *MemoryStorage) updateResource(ref resourceRef, change func(resourceFields) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	fields, err := s.resourceLocked(ref)
	if err != nil {
		return err
	}

	if err := change(fields); err != nil {
		return err
	}

	s.saveLocked()

	return nil
}

// TagResource adds tags to a stream or consumer.
func (s *MemoryStorage) TagResource(_ context.Context, ref resourceRef, tags map[string]string) error {
	return s.updateResource(ref, func(fields resourceFields) error {
		merged, err := mergeTags(*fields.tags, tags)
		if err != nil {
			return err
		}

		*fields.tags = merged

		return nil
	})
}

// UntagResource removes tags from a stream or consumer.
func (s *MemoryStorage) UntagResource(_ context.Context, ref resourceRef, keys []string) error {
	if err := checkTagKeys(keys); err != nil {
		return err
	}

	return s.updateResource(ref, func(fields resourceFields) error {
		for _, key := range keys {
			delete(*fields.tags, key)
		}

		return nil
	})
}

// ResourceTags returns a copy of the tags of a stream or consumer.
func (s *MemoryStorage) ResourceTags(_ context.Context, ref resourceRef) (map[string]string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	fields, err := s.resourceLocked(ref)
	if err != nil {
		return nil, err
	}

	return maps.Clone(*fields.tags), nil
}

// PutResourcePolicy sets the policy of a stream or consumer. kumo keeps it and
// does not enforce it.
func (s *MemoryStorage) PutResourcePolicy(_ context.Context, ref resourceRef, document string) error {
	var parsed map[string]any
	if json.Unmarshal([]byte(document), &parsed) != nil || parsed["Statement"] == nil {
		return &ServiceError{Code: errInvalidArgument, Message: "Policy must be a JSON policy document with a Statement"}
	}

	return s.updateResource(ref, func(fields resourceFields) error {
		*fields.policy = document

		return nil
	})
}

// ResourcePolicy returns the policy of a stream or consumer.
func (s *MemoryStorage) ResourcePolicy(_ context.Context, ref resourceRef) (string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	fields, err := s.resourceLocked(ref)
	if err != nil {
		return "", err
	}

	if *fields.policy == "" {
		return "", errNoPolicy()
	}

	return *fields.policy, nil
}

// DeleteResourcePolicy removes the policy of a stream or consumer.
func (s *MemoryStorage) DeleteResourcePolicy(_ context.Context, ref resourceRef) error {
	return s.updateResource(ref, func(fields resourceFields) error {
		if *fields.policy == "" {
			return errNoPolicy()
		}

		*fields.policy = ""

		return nil
	})
}

func errNoPolicy() error {
	return &ServiceError{Code: errResourceNotFound, Message: "The resource has no policy"}
}

// PutResourcePolicy handles the PutResourcePolicy API.
func (s *Service) PutResourcePolicy(w http.ResponseWriter, r *http.Request) {
	serve(w, r, s.putResourcePolicy)
}

func (s *Service) putResourcePolicy(ctx context.Context, req *PutResourcePolicyRequest) (*EmptyResponse, error) {
	ref, err := resolveResource(req.ResourceARN)
	if err != nil {
		return nil, err
	}

	return done(s.storage.PutResourcePolicy(ctx, ref, req.Policy))
}

// GetResourcePolicy handles the GetResourcePolicy API.
func (s *Service) GetResourcePolicy(w http.ResponseWriter, r *http.Request) {
	serve(w, r, s.getResourcePolicy)
}

func (s *Service) getResourcePolicy(ctx context.Context, req *ResourcePolicyRequest) (*GetResourcePolicyResponse, error) {
	ref, err := resolveResource(req.ResourceARN)
	if err != nil {
		return nil, err
	}

	policy, err := s.storage.ResourcePolicy(ctx, ref)
	if err != nil {
		return nil, fmt.Errorf("failed to get resource policy: %w", err)
	}

	return &GetResourcePolicyResponse{Policy: policy}, nil
}

// DeleteResourcePolicy handles the DeleteResourcePolicy API.
func (s *Service) DeleteResourcePolicy(w http.ResponseWriter, r *http.Request) {
	serve(w, r, s.deleteResourcePolicy)
}

func (s *Service) deleteResourcePolicy(ctx context.Context, req *ResourcePolicyRequest) (*EmptyResponse, error) {
	ref, err := resolveResource(req.ResourceARN)
	if err != nil {
		return nil, err
	}

	return done(s.storage.DeleteResourcePolicy(ctx, ref))
}
