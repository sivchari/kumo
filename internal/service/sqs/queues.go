package sqs

import (
	"context"
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/sivchari/kumo/internal/service"
)

// Queue name rules; the messages are the ones SQS answers a refused name with.
const (
	maxQueueNameLength  = 80
	fifoQueueNameSuffix = ".fifo"

	messageStandardQueueName = "Can only include alphanumeric characters, hyphens, or underscores. 1 to 80 in length"
	messageFifoQueueName     = "The name of a FIFO queue can only include alphanumeric characters, hyphens, or underscores, must end with .fifo suffix and be 1 to 80 in length."
)

// CreateQueue creates a new queue.
func (s *MemoryStorage) CreateQueue(_ context.Context, name string, attributes, tags map[string]string) (*Queue, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	// Only the FifoQueue attribute designates a FIFO queue; a name ending in
	// ".fifo" does not, and is refused for a standard queue.
	isFifo := attributes[queueAttrFifoQueue] == attrValueTrue

	if err := validateQueueName(name, isFifo); err != nil {
		return nil, err
	}

	if err := validateQueueAttributes(attributes, true, isFifo); err != nil {
		return nil, err
	}

	if err := validateRedriveDocuments(attributes); err != nil {
		return nil, err
	}

	queueURL := fmt.Sprintf("%s/%s/%s", s.queueBaseURL(), service.AccountID(), name)

	if qd, exists := s.Queues[queueURL]; exists {
		if err := recreateConflict(qd.Queue, attributes, tags); err != nil {
			return nil, err
		}

		return qd.Queue.clone(), nil
	}

	if err := s.validateDeadLetterTarget(attributes[queueAttrRedrivePolicy], queueARN(name), isFifo); err != nil {
		return nil, err
	}

	queue := newQueue(name, queueURL, tags, isFifo, time.Now())

	applyQueueAttributes(queue, attributes)

	if err := validateAttributeCombination(queue); err != nil {
		return nil, err
	}

	qd := &QueueData{
		Queue:    queue,
		Messages: make([]*Message, 0),
		Inflight: make(map[string]*Message),
	}

	if isFifo {
		qd.DeduplicationCache = make(map[string]DeduplicationEntry)
	}

	s.Queues[queueURL] = qd

	s.saveLocked()

	return queue.clone(), nil
}

// newQueue returns a queue carrying the documented default of every attribute.
func newQueue(name, queueURL string, tags map[string]string, isFifo bool, now time.Time) *Queue {
	queue := &Queue{
		Name:                   name,
		URL:                    queueURL,
		ARN:                    queueARN(name),
		Tags:                   maps.Clone(tags),
		CreatedTimestamp:       now,
		LastModifiedTimestamp:  now,
		VisibilityTimeout:      defaultVisibilityTimeout,
		MessageRetentionPeriod: defaultMessageRetentionPeriod,
		MaxMessageSize:         defaultMaximumMessageSize,
		FifoQueue:              isFifo,
	}

	if isFifo {
		queue.DeduplicationScope = deduplicationScopeQueue
		queue.FifoThroughputLimit = throughputLimitPerQueue
	}

	return queue
}

// validateQueueName refuses a name a queue of the requested kind cannot carry. A
// FIFO queue's name must end in ".fifo", a standard queue's name must not, and
// both are 1 to 80 alphanumeric, hyphen or underscore characters before the suffix.
func validateQueueName(name string, fifo bool) error {
	base := name
	suffixed := true

	if fifo {
		suffixed = strings.HasSuffix(name, fifoQueueNameSuffix)
		base = strings.TrimSuffix(name, fifoQueueNameSuffix)
	}

	if suffixed && len(name) <= maxQueueNameLength && base != "" && !strings.ContainsFunc(base, func(r rune) bool { return !isQueueNameCharacter(r) }) {
		return nil
	}

	message := messageStandardQueueName
	if fifo {
		message = messageFifoQueueName
	}

	return &QueueError{Code: errCodeInvalidParameterValue, Message: message}
}

func isQueueNameCharacter(r rune) bool {
	return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-'
}

// DeleteQueue deletes a queue.
func (s *MemoryStorage) DeleteQueue(_ context.Context, queueURL string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	storedURL, qd, err := s.resolveQueueData(queueURL)
	if err != nil {
		return err
	}

	delete(s.Queues, storedURL)
	s.dropMoveTasks(qd.Queue.ARN)

	// Long polls wake to find their queue gone.
	qd.broadcastLocked()

	s.saveLocked()

	return nil
}

// ListQueues lists all queues.
func (s *MemoryStorage) ListQueues(_ context.Context, prefix string) ([]string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	urls := make([]string, 0, len(s.Queues))

	for url, qd := range s.Queues {
		if prefix == "" || len(qd.Queue.Name) >= len(prefix) && qd.Queue.Name[:len(prefix)] == prefix {
			urls = append(urls, url)
		}
	}

	// Name order, which a ListQueues NextToken relies on.
	slices.SortFunc(urls, func(a, b string) int { return strings.Compare(path.Base(a), path.Base(b)) })

	return urls, nil
}

// GetQueueURL gets the URL for a queue by name.
func (s *MemoryStorage) GetQueueURL(_ context.Context, name string) (string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	for url, qd := range s.Queues {
		if qd.Queue.Name == name {
			return url, nil
		}
	}

	return "", ErrQueueDoesNotExist
}

// GetQueue gets a queue by URL.
func (s *MemoryStorage) GetQueue(_ context.Context, queueURL string) (*Queue, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	_, qd, err := s.resolveQueueData(queueURL)
	if err != nil {
		return nil, err
	}

	return qd.Queue.clone(), nil
}

// ListQueueTags gets the tags for a queue.
func (s *MemoryStorage) ListQueueTags(_ context.Context, queueURL string) (map[string]string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	_, qd, err := s.resolveQueueData(queueURL)
	if err != nil {
		return nil, err
	}

	return maps.Clone(qd.Queue.Tags), nil
}

// TagQueue adds or updates tags for a queue.
func (s *MemoryStorage) TagQueue(_ context.Context, queueURL string, tags map[string]string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	_, qd, err := s.resolveQueueData(queueURL)
	if err != nil {
		return err
	}

	if qd.Queue.Tags == nil {
		qd.Queue.Tags = make(map[string]string, len(tags))
	}

	maps.Copy(qd.Queue.Tags, tags)

	qd.Queue.LastModifiedTimestamp = time.Now()

	s.saveLocked()

	return nil
}

// UntagQueue removes tags from a queue.
func (s *MemoryStorage) UntagQueue(_ context.Context, queueURL string, tagKeys []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	_, qd, err := s.resolveQueueData(queueURL)
	if err != nil {
		return err
	}

	for _, key := range tagKeys {
		delete(qd.Queue.Tags, key)
	}

	qd.Queue.LastModifiedTimestamp = time.Now()

	s.saveLocked()

	return nil
}

// PurgeQueue purges all messages from a queue.
func (s *MemoryStorage) PurgeQueue(_ context.Context, queueURL string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	_, qd, err := s.resolveQueueData(queueURL)
	if err != nil {
		return err
	}

	qd.Messages = make([]*Message, 0)
	qd.Inflight = make(map[string]*Message)

	s.saveLocked()

	return nil
}
