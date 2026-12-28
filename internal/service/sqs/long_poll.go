package sqs

import "time"

// broadcastLocked wakes every receiver currently long polling on the queue.
// Deleting the queue calls it too, to end those polls, as does a new delay on a
// FIFO queue.
// Call it after a mutation that may make a message receivable: a send, a
// visibility change, a FIFO delete that unlocks a message group, or a move to
// a dead letter queue. It closes the current notify channel, so that the next
// receive to wait makes a fresh one. A closed channel stays closed, so a
// receiver that captured it but has not parked yet still sees the change, and
// every waiter is released. A non-blocking send wakes at most one of them, and
// in that gap is dropped or buffered for only one.
// Time passing is not a mutation; receivers cover it with nextVisibleAt.
// The caller must hold MemoryStorage.mu for writing.
func (qd *QueueData) broadcastLocked() {
	if qd.notify != nil {
		close(qd.notify)
	}

	qd.notify, qd.watchers = nil, 0
}

// watchLocked returns the channel the next broadcastLocked closes, and counts
// the caller as waiting for it until it passes the channel to unwatchLocked.
// The channel is made for those waiting and dropped with the last of them: the
// storage outlives a testing/synctest bubble, and a channel made inside one
// cannot be used outside of it.
// The caller must hold MemoryStorage.mu for writing.
func (qd *QueueData) watchLocked() <-chan struct{} {
	if qd.notify == nil {
		qd.notify = make(chan struct{})
	}

	qd.watchers++

	return qd.notify
}

// unwatchLocked ends a wait for notify, which broadcastLocked may have closed.
// The caller must hold MemoryStorage.mu for writing.
func (qd *QueueData) unwatchLocked(notify <-chan struct{}) {
	if notify == nil || notify != qd.notify {
		return
	}

	qd.watchers--
	if qd.watchers == 0 {
		qd.notify = nil
	}
}

// unwatch is unwatchLocked under the lock. qd may be nil if notify is.
func (s *MemoryStorage) unwatch(qd *QueueData, notify <-chan struct{}) {
	if notify == nil {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	qd.unwatchLocked(notify)
}

// nextVisibleAt returns the earliest time after now at which a message in
// Messages or Inflight becomes receivable, or the zero Time if there is none.
// Messages whose VisibleAt has already passed are skipped: they are receivable
// now, or held back by a FIFO group lock that only a mutation can release.
func (qd *QueueData) nextVisibleAt(now time.Time) time.Time {
	var next time.Time

	consider := func(visibleAt time.Time) {
		if visibleAt.After(now) && (next.IsZero() || visibleAt.Before(next)) {
			next = visibleAt
		}
	}

	for _, msg := range qd.Messages {
		consider(msg.VisibleAt)
	}

	for _, msg := range qd.Inflight {
		consider(msg.VisibleAt)
	}

	return next
}
