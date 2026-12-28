package sqs

import (
	"context"
	"slices"
	"strconv"
	"time"
)

// messageCounts splits the queue's messages the way SQS reports them: the ones
// available for retrieval, the ones still waiting out their delay and the ones
// in flight. A received message whose visibility window has ended is available,
// though it stays in Inflight until the next receive.
func (qd *QueueData) messageCounts(now time.Time) (visible, delayed, inflight int) {
	for _, msg := range qd.Messages {
		if msg.VisibleAt.After(now) {
			delayed++

			continue
		}

		visible++
	}

	for _, msg := range qd.Inflight {
		if msg.VisibleAt.After(now) {
			inflight++

			continue
		}

		visible++
	}

	return visible, delayed, inflight
}

// GetQueueAttributes gets queue attributes.
func (s *MemoryStorage) GetQueueAttributes(_ context.Context, queueURL string, attributeNames []string) (map[string]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	_, qd, err := s.resolveQueueData(queueURL)
	if err != nil {
		return nil, err
	}

	if err := validateAttributeNames(attributeNames); err != nil {
		return nil, err
	}

	now := time.Now()

	// Expired messages are not counted.
	if qd.expireMessages(now) {
		s.saveLocked()
	}

	visible, delayed, inflight := qd.messageCounts(now)

	allAttrs := qd.Queue.configuredAttributes()
	allAttrs[queueAttrApproximateNumberOfMessages] = strconv.Itoa(visible)
	allAttrs[queueAttrApproximateMessagesDelayed] = strconv.Itoa(delayed)
	allAttrs[queueAttrApproximateMessagesNotVisible] = strconv.Itoa(inflight)

	if slices.Contains(attributeNames, queueAttrAll) {
		return allAttrs, nil
	}

	result := make(map[string]string)

	for _, name := range attributeNames {
		if val, ok := allAttrs[name]; ok {
			result[name] = val
		}
	}

	return result, nil
}

// SetQueueAttributes sets queue attributes.
func (s *MemoryStorage) SetQueueAttributes(_ context.Context, queueURL string, attributes map[string]string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	_, qd, err := s.resolveQueueData(queueURL)
	if err != nil {
		return err
	}

	if err := validateQueueAttributes(attributes, false, qd.Queue.FifoQueue); err != nil {
		return err
	}

	if err := validateRedriveDocuments(attributes); err != nil {
		return err
	}

	if err := s.validateDeadLetterTarget(attributes[queueAttrRedrivePolicy], qd.Queue.ARN, qd.Queue.FifoQueue); err != nil {
		return err
	}

	// The call is applied to a copy so a combination SQS refuses leaves the
	// queue untouched.
	updated := *qd.Queue

	applyQueueAttributes(&updated, attributes)

	if err := validateAttributeCombination(&updated); err != nil {
		return err
	}

	updated.LastModifiedTimestamp = time.Now()
	delayChanged := updated.DelaySeconds != qd.Queue.DelaySeconds
	*qd.Queue = updated

	// The queue delay is retroactive on a FIFO queue only.
	if updated.FifoQueue && delayChanged {
		qd.redelayLocked()
	}

	s.saveLocked()

	return nil
}

// redelayLocked applies the queue's DelaySeconds to the messages it holds that
// have not been received yet, counting from when each joined it: when it was
// sent, or when it was moved there as to a dead letter queue. The caller must
// hold MemoryStorage.mu for writing.
func (qd *QueueData) redelayLocked() {
	delay := time.Duration(qd.Queue.DelaySeconds) * time.Second

	for _, msg := range qd.Messages {
		if msg.ReceiveCount != 0 {
			continue
		}

		enqueued := msg.SentTimestamp
		if !msg.MovedAt.IsZero() {
			enqueued = msg.MovedAt
		}

		msg.VisibleAt = enqueued.Add(delay)
	}

	qd.broadcastLocked()
}
