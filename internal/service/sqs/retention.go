package sqs

import (
	"cmp"
	"maps"
	"slices"
	"time"
)

// expireMessages deletes the messages older than the queue's retention period,
// in flight or not, and reports whether there was one. It runs when the queue
// is looked at, so nothing has to wake up for it. Must be called under lock.
func (qd *QueueData) expireMessages(now time.Time) bool {
	retention := time.Duration(cmp.Or(qd.Queue.MessageRetentionPeriod, defaultMessageRetentionPeriod)) * time.Second

	expired := func(msg *Message) bool {
		since := msg.SentTimestamp
		// A move to the dead letter queue restarts the age on a FIFO queue only.
		if qd.Queue.FifoQueue && !msg.MovedAt.IsZero() {
			since = msg.MovedAt
		}

		return now.Sub(since) >= retention
	}

	waiting, inflight := len(qd.Messages), len(qd.Inflight)

	qd.Messages = slices.DeleteFunc(qd.Messages, expired)
	maps.DeleteFunc(qd.Inflight, func(_ string, msg *Message) bool { return expired(msg) })

	// Dropping a message in flight unlocks its FIFO message group.
	if qd.Queue.FifoQueue && len(qd.Inflight) != inflight {
		qd.broadcastLocked()
	}

	return len(qd.Messages) != waiting || len(qd.Inflight) != inflight
}
