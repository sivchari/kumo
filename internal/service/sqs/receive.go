package sqs

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/sivchari/kumo/internal/service"
)

// Bounds SQS accepts for WaitTimeSeconds and ReceiveMessageWaitTimeSeconds.
const (
	minReceiveWaitSeconds = 0
	maxReceiveWaitSeconds = 20
)

// ReceiveOption configures optional parameters of Storage.ReceiveMessage.
type ReceiveOption func(*receiveOptions)

type receiveOptions struct {
	// visibilityTimeout is the one the receive asks for, nil when it asks for none.
	visibilityTimeout *int

	// attemptID is the ReceiveRequestAttemptId of the call.
	attemptID string

	// polled, when set, holds the queue the receive first found.
	polled **QueueData

	// callerErr, when set, reports why the caller no longer takes messages.
	callerErr func() error
}

// forCaller keeps messages out of flight once ctx is done: nobody is left to
// process them.
func forCaller(ctx context.Context) ReceiveOption {
	return func(o *receiveOptions) { o.callerErr = ctx.Err }
}

// checkCaller returns why the caller no longer takes messages, or nil.
func (o *receiveOptions) checkCaller() error {
	if o.callerErr == nil {
		return nil
	}

	if err := o.callerErr(); err != nil {
		return fmt.Errorf("receive message cancelled: %w", err)
	}

	return nil
}

// pollingQueue ties the receives of one long poll to the queue the first of them
// found, which it records in polled.
func pollingQueue(polled **QueueData) ReceiveOption {
	return func(o *receiveOptions) { o.polled = polled }
}

// stayOn refuses qd when the poll began on another queue: the one it polls has
// been deleted, and qd only took over its URL.
func (o *receiveOptions) stayOn(qd *QueueData) error {
	if o.polled == nil {
		return nil
	}

	if *o.polled == nil {
		*o.polled = qd
	}

	if *o.polled != qd {
		return ErrQueueDoesNotExist
	}

	return nil
}

// newReceiveOptions applies opts. A non-zero visibilityTimeout is a requested
// one too; zero stands for none, which only WithVisibilityTimeout can tell from
// a requested 0.
func newReceiveOptions(visibilityTimeout int, opts []ReceiveOption) receiveOptions {
	var o receiveOptions
	if visibilityTimeout != 0 {
		o.visibilityTimeout = &visibilityTimeout
	}

	for _, opt := range opts {
		opt(&o)
	}

	return o
}

// timeout returns how long the received messages stay hidden: the requested
// visibility timeout when there is one, and the queue's otherwise.
func (o *receiveOptions) timeout(queue *Queue) int {
	if o.visibilityTimeout != nil {
		return *o.visibilityTimeout
	}

	return queue.VisibilityTimeout
}

// WithVisibilityTimeout hides the received messages for seconds instead of the
// queue's VisibilityTimeout, even when it is zero. A nil seconds leaves the
// queue's in force.
func WithVisibilityTimeout(seconds *int) ReceiveOption {
	return func(o *receiveOptions) {
		if seconds != nil {
			o.visibilityTimeout = seconds
		}
	}
}

// ReceiveMessage receives messages from a queue.
// The long-poll duration is waitTimeSeconds when the caller sent one, and the
// queue's ReceiveMessageWaitTimeSeconds when it did not; a duration above zero
// makes the call wait for a message to arrive. Deleting the queue ends the wait
// with ErrQueueDoesNotExist, also when a queue of the same name replaces it.
// A server that stops ends it with no messages.
func (s *MemoryStorage) ReceiveMessage(ctx context.Context, queueURL string, maxMessages, visibilityTimeout int, waitTimeSeconds *int, opts ...ReceiveOption) ([]*Message, error) {
	wait, err := s.receiveWaitTime(queueURL, waitTimeSeconds)
	if err != nil {
		return nil, err
	}

	var polled *QueueData

	opts = append(slices.Clip(opts), pollingQueue(&polled), forCaller(ctx))

	// Try to receive messages immediately.
	result, notify, visibleAt, err := s.receiveMessagesLocked(queueURL, maxMessages, visibilityTimeout, opts...)
	if err != nil {
		return nil, err
	}

	// A closure, to end the wait of whichever look at the queue was the last.
	defer func() { s.unwatch(polled, notify) }()

	if len(result) > 0 || wait <= 0 {
		return result, nil
	}

	// Long polling: wait for messages or timeout.
	timer := time.NewTimer(time.Duration(wait) * time.Second)
	defer timer.Stop()

	waiting, stopWaiting := service.WaitingContext(ctx)
	defer stopWaiting()

	for {
		// A nil channel is never selected, so no message to wait for means no wake-up.
		var visible <-chan time.Time
		if !visibleAt.IsZero() {
			visible = time.After(time.Until(visibleAt))
		}

		select {
		case <-waiting.Done():
			if ctx.Err() != nil {
				return nil, fmt.Errorf("receive message cancelled: %w", ctx.Err())
			}

			// The server is stopping: the caller is answered as if the wait had
			// run out.
			return []*Message{}, nil
		case <-timer.C:
			return []*Message{}, nil
		case <-notify: // a mutation may have made a message receivable
		case <-visible: // a delay or visibility timeout has run out
		}

		// Both inputs are replaced: the woken notify channel is closed and
		// would spin the loop, and visibleAt is now in the past.
		s.unwatch(polled, notify)

		result, notify, visibleAt, err = s.receiveMessagesLocked(queueURL, maxMessages, visibilityTimeout, opts...)
		if err != nil {
			return nil, err
		}

		if len(result) > 0 {
			return result, nil
		}
	}
}

// receiveWaitTime resolves the long-poll duration for a receive: the caller's
// WaitTimeSeconds when it sent one, and the queue's ReceiveMessageWaitTimeSeconds
// when the field was omitted, which is what SQS does. A caller that sends 0
// explicitly still gets an immediate return.
func (s *MemoryStorage) receiveWaitTime(queueURL string, requested *int) (int, error) {
	if requested != nil {
		if *requested < minReceiveWaitSeconds || *requested > maxReceiveWaitSeconds {
			return 0, &QueueError{
				Code:    errCodeInvalidParameterValue,
				Message: fmt.Sprintf("Value %d for parameter WaitTimeSeconds is invalid. Reason: Must be >= %d and <= %d, if provided.", *requested, minReceiveWaitSeconds, maxReceiveWaitSeconds),
			}
		}

		return *requested, nil
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	_, qd, err := s.resolveQueueData(queueURL)
	if err != nil {
		return 0, err
	}

	return qd.Queue.ReceiveWaitTimeSeconds, nil
}

// receiveMessagesLocked attempts to receive messages while holding the lock.
// Returns what long polling waits on if no messages are available: the notify
// channel, nil when there are messages, and the time the next message becomes
// visible (zero if none will). Both are read under the same lock as the
// delivery, so no change is missed.
func (s *MemoryStorage) receiveMessagesLocked(queueURL string, maxMessages, visibilityTimeout int, opts ...ReceiveOption) ([]*Message, <-chan struct{}, time.Time, error) {
	o := newReceiveOptions(visibilityTimeout, opts)

	s.mu.Lock()
	defer s.mu.Unlock()

	// Asked under the lock, as the caller may leave while this waits for it.
	if err := o.checkCaller(); err != nil {
		return nil, nil, time.Time{}, err
	}

	_, qd, err := s.resolveQueueData(queueURL)
	if err != nil {
		return nil, nil, time.Time{}, err
	}

	if err := o.stayOn(qd); err != nil {
		return nil, nil, time.Time{}, err
	}

	timeout := o.timeout(qd.Queue)
	now := time.Now()

	qd.expireMessages(now)
	s.requeueExpiredMessages(qd, now)

	result := qd.replayAttempt(o.attemptID, now, timeout)
	if result == nil {
		result = s.deliverPending(qd, now, timeout, maxMessages)
		qd.rememberAttempt(o.attemptID, result, now)
	}

	s.saveLocked()

	var notify <-chan struct{}
	if len(result) == 0 {
		notify = qd.watchLocked()
	}

	return result, notify, qd.nextVisibleAt(now), nil
}

// deliverPending delivers up to maxMessages of the queue's messages and returns
// copies of them. Must be called under lock.
func (s *MemoryStorage) deliverPending(qd *QueueData, now time.Time, timeout, maxMessages int) []*Message {
	result := make([]*Message, 0, maxMessages)
	remaining := make([]*Message, 0, len(qd.Messages))

	lockedGroups := qd.lockedMessageGroups()

	// A queue that is its own dead letter queue gets messages back while the
	// loop runs, so they are collected apart from the ones it reads.
	pending := qd.Messages
	qd.Messages = nil

	for _, msg := range pending {
		if len(result) >= maxMessages {
			remaining = append(remaining, msg)

			continue
		}

		if msg.VisibleAt.After(now) {
			remaining = append(remaining, msg)

			continue
		}

		if lockedGroups != nil && msg.MessageGroupID != "" {
			if _, locked := lockedGroups[msg.MessageGroupID]; locked {
				remaining = append(remaining, msg)

				continue
			}
		}

		if s.deliverMessage(qd, msg, now, timeout) {
			result = append(result, msg.clone())
		}
	}

	qd.Messages = append(remaining, qd.Messages...)

	return result
}

// deliverMessage makes a message invisible and adds it to inflight.
// Returns true if delivered, false if moved to DLQ. Must be called under lock.
func (s *MemoryStorage) deliverMessage(qd *QueueData, msg *Message, now time.Time, visibilityTimeout int) bool {
	msg.ReceiptHandle = newReceiptHandle(qd.Queue.Name, msg.MessageID)
	msg.VisibleAt = now.Add(time.Duration(visibilityTimeout) * time.Second)
	msg.ReceiveCount++
	msg.Attributes["ApproximateReceiveCount"] = fmt.Sprintf("%d", msg.ReceiveCount)

	if msg.Attributes["ApproximateFirstReceiveTimestamp"] == "" {
		msg.Attributes["ApproximateFirstReceiveTimestamp"] = fmt.Sprintf("%d", now.UnixMilli())
	}

	if qd.Queue.MaxReceiveCount > 0 && msg.ReceiveCount > qd.Queue.MaxReceiveCount &&
		s.moveToDeadLetterQueue(qd.Queue.ARN, qd.Queue.DeadLetterTargetArn, msg) {
		return false
	}

	qd.Inflight[msg.ReceiptHandle] = msg

	return true
}
