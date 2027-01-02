package lambda

import (
	"context"
	"encoding/base64"
	"hash/crc32"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"
)

// Delays between the attempts at a batch that failed. Lambda's are longer.
const (
	streamRetryDelay    = 100 * time.Millisecond
	streamMaxRetryDelay = 5 * time.Second
)

const (
	// maxPayloadSize is the largest event Lambda gives a function.
	maxPayloadSize = 6 * 1024 * 1024
	// recordOverhead is about what an event says of a record beyond its data.
	recordOverhead = 600
)

// What a mapping reports as the result of its last processing.
const (
	resultOK      = "OK"
	resultProblem = "PROBLEM: "
	resultFailed  = resultProblem + "Function call failed"
)

// Why a mapping gave up on records, as its destination is told.
const (
	conditionRetriesExhausted = "RetryAttemptsExhausted"
	conditionRecordAge        = "RecordAgeExceeded"
)

// shardReader reads one shard for a mapping.
type shardReader struct {
	poller  *streamPoller
	mapping *EventSourceMapping
	source  StreamSource
	stream  *SourceStream
	shardID string
	// since is where a mapping that starts at LATEST reads from.
	since   time.Time
	readers *mappingReaders
}

// delivery is a batch on its way to the function.
type delivery struct {
	batch []StreamRecord
	// ordered is set when no other batch of the shard is on its way, so that
	// what has been processed may be saved.
	ordered bool
	// retries counts against the limit of the mapping, invoked is what the
	// destination is told.
	retries, invoked int
	delay            time.Duration
	// last is the latest invocation, or nil.
	last *invocation
}

// read delivers the records of the shard until none are left, or until ctx is
// done. Where it got to is saved after what was delivered or given up.
func (r *shardReader) read(ctx context.Context) {
	m, store := r.mapping, r.poller.store
	limit := min(m.BatchSize*r.parallelization(), maxBatchSize)
	window := time.Duration(m.MaximumBatchingWindowInSeconds) * time.Second

	for ctx.Err() == nil {
		// A mapping that was deleted has no progress, and must not start over.
		progress, ok := store.shardProgress(m.UUID, r.shardID)
		if !ok {
			return
		}

		records, ended, err := r.source.Read(ctx, r.stream.ARN, r.shardID, r.position(progress), limit)
		if err != nil {
			store.setProcessingResult(m.UUID, resultProblem+err.Error())

			return
		}

		if len(records) == 0 {
			r.readers.stopWaiting(r.shardID)

			if ended {
				progress.Done = true
				store.saveShardProgress(m.UUID, r.shardID, progress)
			}

			return
		}

		// Nothing more comes to a closed shard.
		if !ended && len(records) < limit && !r.readers.waited(r.shardID, window) {
			return
		}

		r.readers.stopWaiting(r.shardID)

		if !r.deliverLanes(ctx, r.matching(records)) {
			return
		}

		r.checkpoint(ctx, records[len(records)-1].SequenceNumber)
	}
}

// position returns where to read the shard from.
func (r *shardReader) position(progress shardCheckpoint) StreamPosition {
	if progress.SequenceNumber != "" {
		return StreamPosition{SequenceNumber: progress.SequenceNumber}
	}

	switch r.mapping.StartingPosition {
	case startingTrimHorizon:
		return StreamPosition{}
	case startingAtTimestamp:
		return StreamPosition{Since: time.UnixMilli(int64(r.mapping.StartingPositionTimestamp * 1000))}
	default:
		return StreamPosition{Since: r.since}
	}
}

// checkpoint saves that the shard was read up to sequenceNumber, unless the
// reader was stopped, and so is no longer the one to say.
func (r *shardReader) checkpoint(ctx context.Context, sequenceNumber string) {
	if ctx.Err() == nil {
		r.poller.store.saveShardProgress(r.mapping.UUID, r.shardID, shardCheckpoint{SequenceNumber: sequenceNumber})
	}
}

func (r *shardReader) parallelization() int {
	if n := r.mapping.ParallelizationFactor; n != nil {
		return *n
	}

	return defaultParallelization
}

// deliverLanes delivers records in as many batches at once as the
// parallelization factor allows, those with one partition key in order. It
// reports false if ctx ended first.
func (r *shardReader) deliverLanes(ctx context.Context, records []StreamRecord) bool {
	lanes := make([][]StreamRecord, r.parallelization())

	for i := range records {
		lane := int(crc32.ChecksumIEEE([]byte(records[i].PartitionKey))) % len(lanes)
		lanes[lane] = append(lanes[lane], records[i])
	}

	if len(lanes) == 1 {
		return r.deliverLane(ctx, lanes[0], true)
	}

	// With several lanes, only the end of what was read says where to go on.
	var (
		running sync.WaitGroup
		stopped atomic.Bool
	)

	for _, lane := range lanes {
		running.Go(func() {
			if !r.deliverLane(ctx, lane, false) {
				stopped.Store(true)
			}
		})
	}

	running.Wait()

	return !stopped.Load()
}

// deliverLane delivers records in order, in batches of the mapping's size.
func (r *shardReader) deliverLane(ctx context.Context, records []StreamRecord, ordered bool) bool {
	for len(records) > 0 {
		n := batchLength(records, r.mapping.BatchSize)
		if !r.deliver(ctx, records[:n], ordered) {
			return false
		}

		records = records[n:]
	}

	return true
}

// batchLength returns how many of records make the next batch: at most size,
// and no more than fit the payload of an invocation.
func batchLength(records []StreamRecord, size int) int {
	payload := 0

	for i := range records {
		payload += base64.StdEncoding.EncodedLen(len(records[i].Data)) + recordOverhead
		if i == size || (i > 0 && payload > maxPayloadSize) {
			return i
		}
	}

	return len(records)
}

// deliver invokes the function with a batch until it succeeds or the mapping
// gives it up. It reports false if ctx ended first.
func (r *shardReader) deliver(ctx context.Context, batch []StreamRecord, ordered bool) bool {
	d := &delivery{batch: batch, ordered: ordered, delay: streamRetryDelay}

	for {
		r.expire(ctx, d)

		if len(d.batch) == 0 {
			return true
		}

		failed, err := r.attempt(ctx, d)

		if ctx.Err() != nil {
			return false
		}

		// A function that was not reached does not use up a retry.
		if err != nil {
			r.poller.store.setProcessingResult(r.mapping.UUID, resultProblem+err.Error())

			if !d.wait(ctx) {
				return false
			}

			continue
		}

		r.processed(ctx, d, failed)

		if len(d.batch) == 0 {
			return true
		}

		if r.bisects(d) {
			// A batch reported in part is split where the report says, and one
			// that failed as a whole in halves. Neither uses up a retry.
			if failed > 0 {
				continue
			}

			half := len(d.batch) / 2

			return r.deliver(ctx, d.batch[:half], ordered) && r.deliver(ctx, d.batch[half:], ordered)
		}

		if r.exhausted(d) {
			r.discard(ctx, d, len(d.batch), conditionRetriesExhausted)

			return ctx.Err() == nil
		}

		d.retries++

		if !d.wait(ctx) {
			return false
		}
	}
}

// bisects reports whether a failed batch is processed in parts.
func (r *shardReader) bisects(d *delivery) bool {
	bisect := r.mapping.BisectBatchOnFunctionError

	return bisect != nil && *bisect && len(d.batch) > 1
}

// exhausted reports whether the delivery has used up the retries of the mapping.
func (r *shardReader) exhausted(d *delivery) bool {
	most := r.mapping.MaximumRetryAttempts

	return most != nil && *most != infinite && d.retries >= *most
}

// expire gives up the records of the delivery that are older than the mapping,
// or the stream, keeps them.
func (r *shardReader) expire(ctx context.Context, d *delivery) {
	age := r.stream.Retention
	if most := r.mapping.MaximumRecordAgeInSeconds; most != nil && *most != infinite {
		age = min(age, time.Duration(*most)*time.Second)
	}

	n := 0
	for n < len(d.batch) && time.Since(d.batch[n].ArrivedAt) > age {
		n++
	}

	if n > 0 {
		r.discard(ctx, d, n, conditionRecordAge)
	}
}

// attempt invokes the function with the batch of the delivery and returns the
// index of the first record to process again. It fails if the function was not
// reached.
func (r *shardReader) attempt(ctx context.Context, d *delivery) (int, error) {
	result, err := r.poller.invoke(ctx, r.mapping.FunctionArn, r.event(ctx, d.batch))
	if err != nil {
		return 0, err
	}

	d.last = result
	d.invoked++

	return r.failedFrom(result, d.batch), nil
}

// processed takes the records before the first failed one off the delivery.
func (r *shardReader) processed(ctx context.Context, d *delivery, failed int) {
	result := resultOK
	if failed < len(d.batch) {
		result = resultFailed
	}

	r.poller.store.setProcessingResult(r.mapping.UUID, result)
	r.advance(ctx, d, failed)
}

// advance takes n records off the front of the delivery.
func (r *shardReader) advance(ctx context.Context, d *delivery, n int) {
	if n == 0 {
		return
	}

	if d.ordered {
		r.checkpoint(ctx, d.batch[n-1].SequenceNumber)
	}

	d.batch = d.batch[n:]
}

// wait waits before the next attempt, longer each time. It reports false if ctx
// ended first.
func (d *delivery) wait(ctx context.Context) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d.delay):
	}

	d.delay = min(d.delay*2, streamMaxRetryDelay)

	return true
}

// discard gives up the first n records of the delivery, describing them to the
// on-failure destination of the mapping if it has one.
func (r *shardReader) discard(ctx context.Context, d *delivery, n int, condition string) {
	records := d.batch[:n]

	slog.Warn("lambda: event source mapping discards records", "mapping", r.mapping.UUID,
		"shard", r.shardID, "records", len(records), "condition", condition)

	r.describe(ctx, d, records, condition)
	r.advance(ctx, d, n)
}

// describe sends the on-failure destination what was given up.
func (r *shardReader) describe(ctx context.Context, d *delivery, records []StreamRecord, condition string) {
	config := r.mapping.DestinationConfig
	sender := r.poller.sender

	if config == nil || config.OnFailure == nil || sender == nil {
		return
	}

	destination := config.OnFailure.Destination

	var event []byte
	// Only S3 stores the records themselves.
	if isS3ARN(destination) {
		event = r.event(ctx, records)
	}

	body, key := r.failureRecord(records, condition, d.last, d.invoked, event)
	if err := sender.Send(ctx, destination, key, body); err != nil {
		slog.Error("lambda: failed to send to the on-failure destination",
			"mapping", r.mapping.UUID, "destination", destination, "error", err)
	}
}
