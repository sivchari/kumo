package kinesis

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"time"
)

const (
	// maxConsumers is the most enhanced fan-out consumers of one stream.
	maxConsumers = 20
	// maxListedConsumers is the most consumers one ListStreamConsumers response
	// holds, and how many it holds when the request names no number.
	maxListedConsumers = 100

	consumerCreating = "CREATING"
	consumerActive   = "ACTIVE"

	errLimitExceeded = "LimitExceededException"
)

var consumerNamePattern = regexp.MustCompile(`^[a-zA-Z0-9_.-]{1,128}$`)

// RegisterStreamConsumer adds an enhanced fan-out consumer to a stream. It can
// subscribe at once.
func (s *MemoryStorage) RegisterStreamConsumer(_ context.Context, streamName, consumerName string, tags map[string]string) (*Consumer, error) {
	if !consumerNamePattern.MatchString(consumerName) {
		return nil, &ServiceError{Code: errValidation, Message: "Invalid ConsumerName"}
	}

	if err := checkTags(tags, maxStreamTags); err != nil {
		return nil, err
	}

	var registered Consumer

	err := s.updateStream(streamName, func(sd *StreamData) error {
		if _, exists := sd.Consumers[consumerName]; exists {
			return &ServiceError{Code: errResourceInUse, Message: "Consumer " + consumerName + " already exists"}
		}

		if len(sd.Consumers) >= maxConsumers {
			return &ServiceError{Code: errLimitExceeded, Message: fmt.Sprintf("A stream has at most %d consumers", maxConsumers)}
		}

		if sd.Consumers == nil {
			sd.Consumers = map[string]*Consumer{}
		}

		now := time.Now()
		consumer := &Consumer{
			Name:      consumerName,
			ARN:       fmt.Sprintf("%s/consumer/%s:%d", sd.Stream.StreamARN, consumerName, now.Unix()),
			CreatedAt: now,
			Tags:      tags,
		}
		sd.Consumers[consumerName] = consumer
		sd.Stream.ConsumerCount++
		registered = *consumer

		return nil
	})
	if err != nil {
		return nil, err
	}

	return &registered, nil
}

// consumerLocked returns the consumer that the reference names.
func (s *MemoryStorage) consumerLocked(ref resourceRef) (*StreamData, *Consumer, error) {
	sd, err := s.streamLocked(ref.stream)
	if err != nil {
		return nil, nil, err
	}

	consumer, ok := sd.Consumers[ref.consumer]
	if !ok || (ref.consumerARN != "" && ref.consumerARN != consumer.ARN) {
		return nil, nil, &ServiceError{Code: errResourceNotFound, Message: "Consumer not found"}
	}

	return sd, consumer, nil
}

// StreamConsumer returns a consumer and the ARN of its stream.
func (s *MemoryStorage) StreamConsumer(_ context.Context, ref resourceRef) (*Consumer, string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	sd, consumer, err := s.consumerLocked(ref)
	if err != nil {
		return nil, "", err
	}

	found := *consumer

	return &found, sd.Stream.StreamARN, nil
}

// DeregisterStreamConsumer removes a consumer from its stream.
func (s *MemoryStorage) DeregisterStreamConsumer(_ context.Context, ref resourceRef) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	sd, consumer, err := s.consumerLocked(ref)
	if err != nil {
		return err
	}

	delete(sd.Consumers, consumer.Name)

	sd.Stream.ConsumerCount--

	s.saveLocked()

	return nil
}

// ListStreamConsumers returns the page of consumers, in the order of their
// names, that follows the consumer named after, and whether more follow it.
func (s *MemoryStorage) ListStreamConsumers(_ context.Context, streamName, after string, size int) ([]*Consumer, bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	sd, err := s.streamLocked(streamName)
	if err != nil {
		return nil, false, err
	}

	var page []*Consumer

	for _, name := range slices.Sorted(maps.Keys(sd.Consumers)) {
		if name <= after {
			continue
		}

		if len(page) == size {
			return page, true, nil
		}

		consumer := *sd.Consumers[name]
		page = append(page, &consumer)
	}

	return page, false, nil
}

func consumerOutput(consumer *Consumer, status string) ConsumerOutput {
	return ConsumerOutput{
		ConsumerName:              consumer.Name,
		ConsumerARN:               consumer.ARN,
		ConsumerStatus:            status,
		ConsumerCreationTimestamp: newTimestamp(consumer.CreatedAt),
	}
}

// RegisterStreamConsumer handles the RegisterStreamConsumer API.
func (s *Service) RegisterStreamConsumer(w http.ResponseWriter, r *http.Request) {
	serve(w, r, s.registerStreamConsumer)
}

func (s *Service) registerStreamConsumer(ctx context.Context, req *RegisterStreamConsumerRequest) (*RegisterStreamConsumerResponse, error) {
	name, err := resolveStreamName("", req.StreamARN)
	if err != nil {
		return nil, err
	}

	consumer, err := s.storage.RegisterStreamConsumer(ctx, name, req.ConsumerName, req.Tags)
	if err != nil {
		return nil, fmt.Errorf("failed to register consumer: %w", err)
	}

	// AWS answers before the consumer is ready, which clients then wait for.
	return &RegisterStreamConsumerResponse{Consumer: consumerOutput(consumer, consumerCreating)}, nil
}

// DescribeStreamConsumer handles the DescribeStreamConsumer API.
func (s *Service) DescribeStreamConsumer(w http.ResponseWriter, r *http.Request) {
	serve(w, r, s.describeStreamConsumer)
}

func (s *Service) describeStreamConsumer(ctx context.Context, req *StreamConsumerRequest) (*DescribeStreamConsumerResponse, error) {
	ref, err := resolveConsumer(req.StreamARN, req.ConsumerName, req.ConsumerARN)
	if err != nil {
		return nil, err
	}

	consumer, streamARN, err := s.storage.StreamConsumer(ctx, ref)
	if err != nil {
		return nil, fmt.Errorf("failed to describe consumer: %w", err)
	}

	return &DescribeStreamConsumerResponse{
		ConsumerDescription: ConsumerDescription{ConsumerOutput: consumerOutput(consumer, consumerActive), StreamARN: streamARN},
	}, nil
}

// DeregisterStreamConsumer handles the DeregisterStreamConsumer API.
func (s *Service) DeregisterStreamConsumer(w http.ResponseWriter, r *http.Request) {
	serve(w, r, s.deregisterStreamConsumer)
}

func (s *Service) deregisterStreamConsumer(ctx context.Context, req *StreamConsumerRequest) (*EmptyResponse, error) {
	ref, err := resolveConsumer(req.StreamARN, req.ConsumerName, req.ConsumerARN)
	if err != nil {
		return nil, err
	}

	return done(s.storage.DeregisterStreamConsumer(ctx, ref))
}

// ListStreamConsumers handles the ListStreamConsumers API.
func (s *Service) ListStreamConsumers(w http.ResponseWriter, r *http.Request) {
	serve(w, r, s.listStreamConsumers)
}

func (s *Service) listStreamConsumers(ctx context.Context, req *ListStreamConsumersRequest) (*ListStreamConsumersResponse, error) {
	stream, err := s.requestedStream(ctx, "", req.StreamARN)
	if err != nil {
		return nil, err
	}

	if at := req.StreamCreationTimestamp; at != nil && *at != newTimestamp(stream.StreamCreationTimestamp) {
		return nil, &ServiceError{Code: errResourceNotFound, Message: msgStreamNotFound}
	}

	size, err := requestedPageSize("MaxResults", req.MaxResults)
	if err != nil {
		return nil, err
	}

	now := time.Now()
	position := shardPageToken{Stream: stream.StreamName}

	if req.NextToken != "" {
		position, err = decodeShardPageToken(req.NextToken, now)
		if err != nil {
			return nil, err
		}

		if position.Stream != stream.StreamName {
			return nil, &ServiceError{Code: errInvalidArgument, Message: "NextToken belongs to another stream"}
		}
	}

	consumers, more, err := s.storage.ListStreamConsumers(ctx, stream.StreamName, position.After, pageSize(size, maxListedConsumers))
	if err != nil {
		return nil, fmt.Errorf("failed to list consumers: %w", err)
	}

	resp := &ListStreamConsumersResponse{Consumers: make([]ConsumerOutput, len(consumers))}
	for i, consumer := range consumers {
		resp.Consumers[i] = consumerOutput(consumer, consumerActive)
	}

	if !more {
		return resp, nil
	}

	resp.NextToken, err = shardPageToken{Stream: stream.StreamName, After: consumers[len(consumers)-1].Name, Issued: now}.encode()
	if err != nil {
		return nil, err
	}

	return resp, nil
}
