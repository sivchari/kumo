package sqs

import (
	"maps"
	"time"
)

// receiveAttemptWindow is how long a ReceiveRequestAttemptId can be retried.
const receiveAttemptWindow = 5 * time.Minute

// receiveAttempt is what a receive of a FIFO queue handed out under a
// ReceiveRequestAttemptId. It is not persisted.
type receiveAttempt struct {
	deliveries []receiveDelivery
	expiresAt  time.Time
}

// receiveDelivery identifies one delivery: a change of visibility moves
// visibleAt, and a delete or a later receive drops the handle.
type receiveDelivery struct {
	handle    string
	visibleAt time.Time
}

// replayAttempt hands out again what the attempt did, hidden anew for timeout
// seconds. It returns nil, so the call is an ordinary receive, when the ID was
// not used, has expired, or one of its messages changed since. Must be called
// under lock.
func (qd *QueueData) replayAttempt(attemptID string, now time.Time, timeout int) []*Message {
	attempt, ok := qd.attempts[attemptID]
	if !ok || now.After(attempt.expiresAt) {
		return nil
	}

	for _, delivery := range attempt.deliveries {
		msg, inflight := qd.Inflight[delivery.handle]
		if !inflight || !msg.VisibleAt.Equal(delivery.visibleAt) {
			return nil
		}
	}

	messages := make([]*Message, len(attempt.deliveries))

	for i, delivery := range attempt.deliveries {
		msg := qd.Inflight[delivery.handle]
		msg.VisibleAt = now.Add(time.Duration(timeout) * time.Second)
		attempt.deliveries[i].visibleAt = msg.VisibleAt
		messages[i] = msg.clone()
	}

	return messages
}

// rememberAttempt records what a receive handed out under attemptID, for a
// retry of it. Must be called under lock.
func (qd *QueueData) rememberAttempt(attemptID string, messages []*Message, now time.Time) {
	maps.DeleteFunc(qd.attempts, func(_ string, attempt receiveAttempt) bool { return now.After(attempt.expiresAt) })

	if attemptID == "" || !qd.Queue.FifoQueue || len(messages) == 0 {
		return
	}

	deliveries := make([]receiveDelivery, len(messages))
	for i, msg := range messages {
		deliveries[i] = receiveDelivery{handle: msg.ReceiptHandle, visibleAt: msg.VisibleAt}
	}

	if qd.attempts == nil {
		qd.attempts = make(map[string]receiveAttempt)
	}

	qd.attempts[attemptID] = receiveAttempt{deliveries: deliveries, expiresAt: now.Add(receiveAttemptWindow)}
}

// WithReceiveRequestAttemptID makes the receive a retry of an earlier one that
// carried the same ID, where the queue is FIFO.
func WithReceiveRequestAttemptID(attemptID string) ReceiveOption {
	return func(o *receiveOptions) { o.attemptID = attemptID }
}
