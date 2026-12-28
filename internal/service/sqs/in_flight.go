package sqs

import (
	"context"
	"maps"
	"slices"
	"time"
)

// ChangeMessageVisibility changes the visibility timeout of an inflight message.
func (s *MemoryStorage) ChangeMessageVisibility(_ context.Context, queueURL, receiptHandle string, visibilityTimeout int) error {
	if visibilityTimeout < 0 || visibilityTimeout > maxVisibilityTimeout {
		return outOfRangeError("VisibilityTimeout", visibilityTimeout, reasonChangedVisibilityRange)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	_, qd, err := s.resolveQueueData(queueURL)
	if err != nil {
		return err
	}

	msg, exists := qd.Inflight[receiptHandle]
	if !exists {
		return ErrReceiptHandleInvalid
	}

	msg.VisibleAt = time.Now().Add(time.Duration(visibilityTimeout) * time.Second)

	qd.broadcastLocked()

	s.saveLocked()

	return nil
}

// DeleteMessage deletes a message from a queue.
func (s *MemoryStorage) DeleteMessage(_ context.Context, queueURL, receiptHandle string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	_, qd, err := s.resolveQueueData(queueURL)
	if err != nil {
		return err
	}

	if _, exists := qd.Inflight[receiptHandle]; exists {
		delete(qd.Inflight, receiptHandle)
	} else if err := qd.deleteByEarlierHandle(receiptHandle); err != nil {
		return err
	}

	// Removing the in-flight message releases its FIFO message group lock.
	if qd.Queue.FifoQueue {
		qd.broadcastLocked()
	}

	s.saveLocked()

	return nil
}

// requeueExpiredMessages moves inflight messages whose visibility timeout has
// expired back to their place in the message queue, so a redelivery keeps the
// order the messages joined in. If the queue has a DLQ configured and the
// message's ReceiveCount has reached MaxReceiveCount, the message is moved to the
// DLQ instead, or stays in this queue if the DLQ is gone. Must be called under
// lock.
func (s *MemoryStorage) requeueExpiredMessages(qd *QueueData, now time.Time) {
	var expired []*Message

	for handle, msg := range qd.Inflight {
		if msg.VisibleAt.After(now) {
			continue
		}

		delete(qd.Inflight, handle)

		expired = append(expired, msg)
	}

	if len(expired) == 0 {
		return
	}

	// Map iteration is unordered, and the order also decides how messages line
	// up in the DLQ.
	slices.SortFunc(expired, compareQueueOrder)

	for _, msg := range expired {
		// Check DLQ redrive policy: if the message has already been received
		// MaxReceiveCount times, move it to the DLQ.
		if qd.Queue.MaxReceiveCount > 0 && msg.ReceiveCount >= qd.Queue.MaxReceiveCount &&
			s.moveToDeadLetterQueue(qd.Queue.ARN, qd.Queue.DeadLetterTargetArn, msg) {
			continue
		}

		qd.Messages = append(qd.Messages, msg)
	}

	slices.SortStableFunc(qd.Messages, compareQueueOrder)
}

// moveToDeadLetterQueue moves a message from the queue identified by sourceArn
// to the dead letter queue, and reports whether there was one to take it. Must
// be called under lock.
func (s *MemoryStorage) moveToDeadLetterQueue(sourceArn, dlqArn string, msg *Message) bool {
	for _, qd := range s.Queues {
		if qd.Queue.ARN != dlqArn {
			continue
		}

		now := time.Now()
		dlqMsg := &Message{
			MessageID:              msg.MessageID,
			Body:                   msg.Body,
			MD5OfBody:              msg.MD5OfBody,
			Attributes:             maps.Clone(msg.Attributes),
			MessageAttributes:      msg.MessageAttributes,
			SentTimestamp:          msg.SentTimestamp,
			VisibleAt:              now,
			MovedAt:                now,
			ReceiveCount:           0,
			MessageGroupID:         msg.MessageGroupID,
			MessageDeduplicationID: msg.MessageDeduplicationID,
			SequenceNumber:         msg.SequenceNumber,

			MessageSystemAttributes: msg.MessageSystemAttributes,
		}

		dlqMsg.Attributes[systemAttributeDeadLetterQueueSourceArn] = sourceArn

		qd.enqueueLocked(dlqMsg)

		qd.broadcastLocked()

		return true
	}

	return false
}
