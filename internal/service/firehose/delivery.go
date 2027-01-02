package firehose

import (
	"context"
	"log/slog"
	"slices"
	"sync"
	"time"
)

const (
	// recordRetention is how long Firehose keeps what it cannot deliver.
	recordRetention = 24 * time.Hour
	// firstRetryDelay doubles with every failed attempt up to
	// objectRetryDelayCap, which is short as a bucket that is missing may be
	// created.
	firstRetryDelay     = time.Second
	objectRetryDelayCap = time.Minute
)

// Objects stores the objects that delivery streams write.
type Objects interface {
	Deliver(ctx context.Context, bucket, key string, body []byte) error
}

// Targets reaches what delivery streams deliver to.
type Targets struct {
	Objects   Objects
	Functions Functions
}

// Run delivers the records of every stream as they become due, until ctx ends.
// It returns once what it started has ended. What it has not delivered stays
// stored.
func (s *MemoryStorage) Run(ctx context.Context, to Targets) {
	var running sync.WaitGroup
	defer running.Wait()

	timer := time.NewTimer(0)
	defer timer.Stop()

	for {
		if next, ok := s.dispatch(ctx, to, &running); ok {
			timer.Reset(time.Until(next))
		} else {
			timer.Stop()
		}

		select {
		case <-ctx.Done():
			return
		case <-s.wake:
		case <-timer.C:
		}
	}
}

// poke makes Run look at the streams again.
func (s *MemoryStorage) poke() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// dispatch starts the work that is due, one goroutine a stream, and returns
// when the next becomes due.
func (s *MemoryStorage) dispatch(ctx context.Context, to Targets, running *sync.WaitGroup) (time.Time, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var next time.Time

	now := time.Now()

	for name, data := range s.Streams {
		if data.busy || ctx.Err() != nil {
			continue
		}

		due, ok := data.due(now)

		switch {
		case !ok:
		case !due.After(now):
			data.busy = true

			running.Go(func() {
				s.work(ctx, to, name, data)
			})
		case next.IsZero() || due.Before(next):
			next = due
		}
	}

	return next, !next.IsZero()
}

// plan returns how the records of the stream are delivered, which is worked out
// once for every version of the destination.
func (d *StreamData) plan() (*deliveryPlan, bool) {
	if !d.planned {
		d.cached, d.planned = nil, true

		if plan, ok := planOf(d.Stream); ok {
			d.cached = plan
		}
	}

	return d.cached, d.cached != nil
}

// due returns when there is next something to do for the stream.
func (d *StreamData) due(now time.Time) (time.Time, bool) {
	var (
		next  time.Time
		found bool
	)

	consider := func(at time.Time) {
		if !found || at.Before(next) {
			next, found = at, true
		}
	}

	// Objects already made are written whatever the destination is now.
	for _, write := range d.Pending {
		consider(write.Next)
	}

	plan, ok := d.plan()
	if !ok {
		// Nothing is delivered: the records are only kept for their retention.
		if len(d.Records) > 0 {
			consider(d.Records[0].Received.Add(recordRetention))
		}

		return next, found
	}

	if at, ok := dueBuffer(d.Records, plan.bucket.window, now); ok {
		consider(at)
	}

	if plan.backup != nil {
		if at, ok := dueBuffer(d.Backup, plan.backup.window, now); ok {
			consider(at)
		}
	}

	return next, found
}

// dueBuffer returns when a buffer of records is to be delivered.
func dueBuffer(records []StoredRecord, window bufferWindow, now time.Time) (time.Time, bool) {
	if len(records) == 0 {
		return time.Time{}, false
	}

	if len(takeDue(records, window, now)) > 0 {
		return now, true
	}

	return records[0].Received.Add(window.interval), true
}

// takeDue returns the records at the head of a buffer that are delivered
// together now: those that fill its size, or all of them once the oldest has
// waited its interval.
func takeDue(records []StoredRecord, window bufferWindow, now time.Time) []StoredRecord {
	if count := filling(records, window.bytes); count > 0 {
		return records[:count]
	}

	if len(records) == 0 || now.Before(records[0].Received.Add(window.interval)) {
		return nil
	}

	return records
}

// filling returns how many records at the head of records it takes to reach
// size, and zero if all of them do not.
func filling(records []StoredRecord, size int) int {
	total := 0

	for i, record := range records {
		total += len(record.Data)

		if total >= size {
			return i + 1
		}
	}

	return 0
}

// work does what is due for one stream.
func (s *MemoryStorage) work(ctx context.Context, to Targets, name string, data *StreamData) {
	defer func() {
		s.mu.Lock()
		data.busy = false
		s.mu.Unlock()
		s.poke()
	}()

	s.mu.Lock()

	plan, ok := data.plan()
	if !ok {
		s.expireLocked(name, data)
	}

	s.mu.Unlock()

	if ok {
		s.deliverRecords(ctx, to, plan, name, data)
		s.deliverBackup(plan, name, data)
	}

	s.writePending(ctx, to, name, data)
}

// expireLocked drops the records whose retention has passed.
func (s *MemoryStorage) expireLocked(name string, data *StreamData) {
	kept := slices.IndexFunc(data.Records, func(record StoredRecord) bool {
		return time.Since(record.Received) < recordRetention
	})
	if kept < 0 {
		kept = len(data.Records)
	}

	if kept == 0 {
		return
	}

	slog.Warn("firehose: records are dropped after their retention", "deliveryStream", name, "records", kept)

	data.Records = slices.Clone(data.Records[kept:])

	s.saveLocked()
}

// deliverRecords makes the writes of the records that are due for the
// destination. The records stay buffered until their writes are stored.
func (s *MemoryStorage) deliverRecords(ctx context.Context, to Targets, plan *deliveryPlan, name string, data *StreamData) {
	s.mu.RLock()
	batch := slices.Clone(takeDue(data.Records, plan.bucket.window, time.Now()))
	s.mu.RUnlock()

	if len(batch) == 0 {
		return
	}

	writes, err := process(ctx, to, plan, batch)
	if err != nil {
		// The records are delivered when kumo next runs.
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.Streams[name] != data {
		return
	}

	data.Records = slices.Clone(data.Records[len(batch):])
	data.Pending = append(data.Pending, writes...)

	s.saveLocked()
}

// deliverBackup makes the write of the source records that are due for the
// backup.
func (s *MemoryStorage) deliverBackup(plan *deliveryPlan, name string, data *StreamData) {
	if plan.backup == nil {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	batch := takeDue(data.Backup, plan.backup.window, time.Now())
	if len(batch) == 0 || s.Streams[name] != data {
		return
	}

	var body []byte
	for _, record := range batch {
		body = append(body, record.Data...)
	}

	at := batch[0].Received.In(plan.zone)
	data.Pending = append(data.Pending, newObject(plan, plan.backup, dataPrefix(plan.backup.prefix, at), at, body))
	data.Backup = slices.Clone(data.Backup[len(batch):])

	s.saveLocked()
}

// writePending attempts the writes that are due, and keeps those that fail for
// another attempt.
func (s *MemoryStorage) writePending(ctx context.Context, to Targets, name string, data *StreamData) {
	var due []*pendingWrite

	s.mu.RLock()
	for _, write := range data.Pending {
		if !write.Next.After(time.Now()) {
			due = append(due, write)
		}
	}
	s.mu.RUnlock()

	for _, write := range due {
		err := to.Objects.Deliver(ctx, write.Bucket, write.Key, write.Body)

		if ctx.Err() != nil {
			return
		}

		s.mu.Lock()

		if s.Streams[name] != data {
			s.mu.Unlock()

			return
		}

		if err == nil {
			data.remove(write)
			s.saveLocked()
		} else {
			data.retryObject(write, err)
		}

		s.mu.Unlock()
	}
}

func (d *StreamData) remove(write *pendingWrite) {
	d.Pending = slices.DeleteFunc(d.Pending, func(other *pendingWrite) bool { return other == write })
}

// failed notes a failed attempt of write, and returns how long to wait for the
// next one.
func failed(write *pendingWrite, err error, limit time.Duration) time.Duration {
	if write.Attempts == 0 {
		write.Since = time.Now()
		slog.Warn("firehose: delivery failed and is retried", "bucket", write.Bucket, "key", write.Key, "error", err)
	}

	write.Attempts++

	delay := firstRetryDelay
	for i := 1; i < write.Attempts && delay < limit; i++ {
		delay *= 2
	}

	return min(delay, limit)
}

// retryObject keeps an object for another attempt, unless its retention has
// passed.
func (d *StreamData) retryObject(write *pendingWrite, err error) {
	write.Next = time.Now().Add(failed(write, err, objectRetryDelayCap))

	if time.Since(write.Since) >= recordRetention {
		slog.Warn("firehose: an object is dropped after its retention", "bucket", write.Bucket, "key", write.Key, "error", err)
		d.remove(write)
	}
}
