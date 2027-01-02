package lambda

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/sivchari/kumo/internal/panics"
)

// streamPollInterval is how often the shards of a mapped stream are looked at.
// Lambda polls a shard once a second; kumo answers sooner.
const streamPollInterval = 250 * time.Millisecond

// StreamSource reads the streams that event source mappings poll. The server
// wiring layer provides an implementation backed by the Kinesis storage.
type StreamSource interface {
	// Describe returns the stream that sourceARN names, which is the ARN of a
	// stream or of one of its consumers.
	Describe(ctx context.Context, sourceARN string) (*SourceStream, error)
	// Read returns up to limit records of a shard from the position, and
	// whether the shard is closed and nothing follows them.
	Read(ctx context.Context, streamARN, shardID string, from StreamPosition, limit int) ([]StreamRecord, bool, error)
}

// SourceStream is a stream that mappings read.
type SourceStream struct {
	ARN       string
	CreatedAt time.Time
	Retention time.Duration
	Shards    []SourceShard
}

// SourceShard is a shard of a stream and the shards it was split or merged
// from, which are read before it.
type SourceShard struct {
	ID      string
	Parents []string
}

// StreamPosition is where to read a shard from: after SequenceNumber, or else
// from the first record that arrived at Since or later. The zero value is the
// oldest record.
type StreamPosition struct {
	SequenceNumber string
	Since          time.Time
}

// StreamRecord is a record of a shard.
type StreamRecord struct {
	SequenceNumber string
	PartitionKey   string
	Data           []byte
	ArrivedAt      time.Time
}

// DestinationSender sends the description of the records that a mapping gave up
// on to its on-failure destination. The key names the object that an S3
// destination stores.
type DestinationSender interface {
	Send(ctx context.Context, destinationARN, key string, body []byte) error
}

// streamStore is what the poller needs to know of the mappings, and keeps of
// how far they have read.
type streamStore interface {
	streamMappings() []*EventSourceMapping
	streamProgress(uuid string, streamCreatedAt time.Time) streamCheckpoint
	shardProgress(uuid, shardID string) (shardCheckpoint, bool)
	saveShardProgress(uuid, shardID string, progress shardCheckpoint)
	setProcessingResult(uuid, result string)
}

// streamPoller invokes the functions of the Kinesis event source mappings with
// the records of their streams.
type streamPoller struct {
	store streamStore
	// functionRole returns the execution role of a function, which its events
	// name. invoke calls the function and waits for its answer.
	functionRole func(ctx context.Context, functionARN string) string
	invoke       func(ctx context.Context, functionARN string, payload []byte) (*invocation, error)

	mu     sync.Mutex
	source StreamSource
	sender DestinationSender
	cancel context.CancelFunc
	done   chan struct{}
}

// mappingPoll is the goroutine that polls a mapping as it was at revision.
type mappingPoll struct {
	revision float64
	cancel   context.CancelFunc
	done     chan struct{}
}

// mappingReaders tracks the shards of one mapping.
type mappingReaders struct {
	mu sync.Mutex
	// busy holds the shards that are being read.
	busy map[string]bool
	// waiting holds since when a shard has had less than a batch to give.
	waiting map[string]time.Time
}

// SetStreamSource gives the event source mappings their streams. It is called
// by the server wiring layer before Start; without it mappings invoke nothing.
func (s *Service) SetStreamSource(source StreamSource) {
	s.streams.mu.Lock()
	defer s.streams.mu.Unlock()

	s.streams.source = source
}

// SetDestinationSender gives the event source mappings a way to their on-failure
// destinations. It is called by the server wiring layer before Start.
func (s *Service) SetDestinationSender(sender DestinationSender) {
	s.streams.mu.Lock()
	defer s.streams.mu.Unlock()

	s.streams.sender = sender
}

// functionRole returns the execution role of a function, or nothing if there is
// no such function.
func (s *Service) functionRole(ctx context.Context, functionARN string) string {
	fn, err := s.storage.ResolveFunction(ctx, functionARN, s.draw())
	if err != nil {
		return ""
	}

	return fn.Role
}

// start polls until stop is called. It does nothing without a source.
func (p *streamPoller) start() {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.source == nil || p.store == nil || p.done != nil {
		return
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	p.cancel, p.done = cancel, done

	go p.run(ctx, p.source, done)
}

// stop ends the polling and the invocations it is waiting for.
func (p *streamPoller) stop() {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.done == nil {
		return
	}

	p.cancel()
	<-p.done

	p.done = nil
}

func (p *streamPoller) run(ctx context.Context, source StreamSource, done chan struct{}) {
	var polls sync.WaitGroup

	defer func() {
		polls.Wait()
		close(done)
	}()

	ticker := time.NewTicker(streamPollInterval)
	defer ticker.Stop()

	polled := map[string]mappingPoll{}

	for {
		p.reconcile(ctx, source, polled, &polls)

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// reconcile starts polling every enabled mapping that is not polled. A mapping
// that was changed or removed is stopped, and polled anew once that is over, so
// that two never read one shard.
func (p *streamPoller) reconcile(ctx context.Context, source StreamSource, polled map[string]mappingPoll, polls *sync.WaitGroup) {
	current := map[string]*EventSourceMapping{}
	for _, m := range p.store.streamMappings() {
		current[m.UUID] = m
	}

	for id, poll := range polled {
		m, enabled := current[id]

		select {
		case <-poll.done:
			delete(polled, id)
		default:
			delete(current, id)

			if !enabled || m.LastModified != poll.revision {
				poll.cancel()
			}
		}
	}

	for id, m := range current {
		pollCtx, cancel := context.WithCancel(ctx)
		poll := mappingPoll{revision: m.LastModified, cancel: cancel, done: make(chan struct{})}
		polled[id] = poll

		polls.Go(func() {
			defer close(poll.done)
			defer cancel()
			defer panics.Recover("lambda: polling an event source panicked", "mapping", id)

			p.pollMapping(pollCtx, source, m)
		})
	}
}

// pollMapping reads the shards of a mapping until ctx is done or the stream
// cannot be described.
func (p *streamPoller) pollMapping(ctx context.Context, source StreamSource, m *EventSourceMapping) {
	// The readers end with the polling: a stream that is gone has nothing to
	// retry.
	ctx, cancel := context.WithCancel(ctx)

	var running sync.WaitGroup

	defer running.Wait()
	defer cancel()

	ticker := time.NewTicker(streamPollInterval)
	defer ticker.Stop()

	readers := &mappingReaders{busy: map[string]bool{}, waiting: map[string]time.Time{}}

	for {
		stream, err := source.Describe(ctx, m.EventSourceArn)
		if err != nil {
			p.store.setProcessingResult(m.UUID, resultProblem+err.Error())

			return
		}

		progress := p.store.streamProgress(m.UUID, stream.CreatedAt)

		for _, shardID := range readable(stream, progress) {
			if !readers.claim(shardID) {
				continue
			}

			reader := &shardReader{
				poller: p, mapping: m, source: source, stream: stream, shardID: shardID, since: progress.Since, readers: readers,
			}

			running.Go(func() {
				defer readers.release(shardID)
				defer panics.Recover("lambda: reading a shard panicked", "mapping", m.UUID, "shard", shardID)

				reader.read(ctx)
			})
		}

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// readable returns the shards of the stream that may be read: those that are
// not finished and whose parents are.
func readable(stream *SourceStream, progress streamCheckpoint) []string {
	// A parent that is no longer listed has no records left.
	unread := make(map[string]bool, len(stream.Shards))
	for _, shard := range stream.Shards {
		unread[shard.ID] = !progress.Shards[shard.ID].Done
	}

	var shards []string

	for _, shard := range stream.Shards {
		if unread[shard.ID] && !slices.ContainsFunc(shard.Parents, func(parent string) bool { return unread[parent] }) {
			shards = append(shards, shard.ID)
		}
	}

	return shards
}

func (r *mappingReaders) claim(shardID string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.busy[shardID] {
		return false
	}

	r.busy[shardID] = true

	return true
}

func (r *mappingReaders) release(shardID string) {
	r.mu.Lock()
	defer r.mu.Unlock()

	delete(r.busy, shardID)
}

// waited reports whether the shard has had less than a batch for window.
func (r *mappingReaders) waited(shardID string, window time.Duration) bool {
	if window <= 0 {
		return true
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	since, ok := r.waiting[shardID]
	if !ok {
		r.waiting[shardID] = time.Now()

		return false
	}

	return time.Since(since) >= window
}

// stopWaiting ends the batching window of a shard.
func (r *mappingReaders) stopWaiting(shardID string) {
	r.mu.Lock()
	defer r.mu.Unlock()

	delete(r.waiting, shardID)
}
