package lambda

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

const (
	testShard     = "shardId-000000000000"
	testStreamARN = "arn:aws:kinesis:us-east-1:000000000000:stream/s"
	// longAfter is far more than any retry waits for.
	longAfter = time.Hour
)

// fakeStream is a stream of one shard. Sequence numbers count from 1.
type fakeStream struct {
	mu      sync.Mutex
	records []StreamRecord
}

func (f *fakeStream) put(key string, data ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()

	for _, d := range data {
		f.records = append(f.records, StreamRecord{
			SequenceNumber: fmt.Sprintf("%06d", len(f.records)+1),
			PartitionKey:   key, Data: []byte(d), ArrivedAt: time.Now(),
		})
	}
}

func (f *fakeStream) Describe(context.Context, string) (*SourceStream, error) {
	return &SourceStream{ARN: testStreamARN, Retention: 24 * time.Hour, Shards: []SourceShard{{ID: testShard}}}, nil
}

func (f *fakeStream) Read(_ context.Context, _, _ string, from StreamPosition, limit int) ([]StreamRecord, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	var out []StreamRecord

	for _, record := range f.records {
		if record.SequenceNumber > from.SequenceNumber && !record.ArrivedAt.Before(from.Since) && len(out) < limit {
			out = append(out, record)
		}
	}

	return out, false, nil
}

// fakeFunction records the batches it is invoked with.
type fakeFunction struct {
	mu      sync.Mutex
	batches []string
	// answer decides how an invocation ends, nil for success.
	answer func(batch string) (*invocation, error)
}

func (f *fakeFunction) invoke(_ context.Context, _ string, payload []byte) (*invocation, error) {
	var event kinesisEvent
	if err := json.Unmarshal(payload, &event); err != nil {
		return nil, fmt.Errorf("event: %w", err)
	}

	data := make([]string, len(event.Records))
	for i := range event.Records {
		data[i] = string(event.Records[i].Kinesis.Data)
	}

	batch := strings.Join(data, " ")

	f.mu.Lock()
	f.batches = append(f.batches, batch)
	answer := f.answer
	f.mu.Unlock()

	if answer != nil {
		return answer(batch)
	}

	return &invocation{}, nil
}

func (f *fakeFunction) seen() []string {
	f.mu.Lock()
	defer f.mu.Unlock()

	return slices.Clone(f.batches)
}

// failing fails the batches that contain poison.
func failing(batch string) (*invocation, error) {
	if strings.Contains(batch, "poison") {
		return &invocation{functionError: functionErrorUnhandled}, nil
	}

	return &invocation{}, nil
}

// sentRecords collects what goes to the on-failure destination.
type sentRecords struct {
	mu      sync.Mutex
	records []failureRecord
}

func (s *sentRecords) Send(_ context.Context, _, _ string, body []byte) error {
	var record failureRecord
	if err := json.Unmarshal(body, &record); err != nil {
		return fmt.Errorf("invocation record: %w", err)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	s.records = append(s.records, record)

	return nil
}

// given says how the destination was told of each batch given up.
func (s *sentRecords) given() []string {
	s.mu.Lock()
	defer s.mu.Unlock()

	out := make([]string, 0, len(s.records))

	for i := range s.records {
		r := &s.records[i]
		out = append(out, fmt.Sprintf("%s %s-%s after %d", r.RequestContext.Condition,
			r.BatchInfo.StartSequenceNumber, r.BatchInfo.EndSequenceNumber, r.RequestContext.ApproximateInvokeCount))
	}

	return out
}

// pollingTest is a poller with a mapping from a fake stream to a fake function.
type pollingTest struct {
	t        *testing.T
	storage  *MemoryStorage
	stream   *fakeStream
	function *fakeFunction
	sent     *sentRecords
	poller   *streamPoller
	mapping  string
}

// newPollingTest must be called in a synctest bubble.
func newPollingTest(t *testing.T, settings func(*CreateEventSourceMappingRequest)) *pollingTest {
	t.Helper()

	p := &pollingTest{
		t: t, storage: newTestStorageWithFunctions(t, testFunctionName),
		stream: &fakeStream{}, function: &fakeFunction{}, sent: &sentRecords{},
	}

	req := &CreateEventSourceMappingRequest{FunctionName: testFunctionName, EventSourceArn: testStreamARN}
	req.StartingPosition = startingTrimHorizon
	req.DestinationConfig = &DestinationConfig{OnFailure: &Destination{Destination: "arn:aws:sqs:us-east-1:000000000000:q"}}

	if settings != nil {
		settings(req)
	}

	m, err := p.storage.CreateEventSourceMapping(t.Context(), req)
	if err != nil {
		t.Fatalf("CreateEventSourceMapping: %v", err)
	}

	p.mapping = m.UUID
	p.start(p.storage)

	return p
}

// start polls the mappings of storage until the test ends.
func (p *pollingTest) start(storage *MemoryStorage) {
	p.poller = &streamPoller{
		store: storage, source: p.stream, sender: p.sent, invoke: p.function.invoke,
		functionRole: func(context.Context, string) string { return "role" },
	}
	p.poller.start()
	p.t.Cleanup(p.poller.stop)
}

// after lets d pass and reports what the function was given and the destination
// told since the start.
func (p *pollingTest) after(d time.Duration, batches, given []string) {
	p.t.Helper()

	time.Sleep(d)
	synctest.Wait()

	if got := p.function.seen(); !slices.Equal(got, batches) {
		p.t.Errorf("batches = %q, want %q", got, batches)
	}

	if got := p.sent.given(); !slices.Equal(got, given) {
		p.t.Errorf("given up = %q, want %q", got, given)
	}
}

func (p *pollingTest) result() string {
	p.t.Helper()

	m, err := p.storage.GetEventSourceMapping(p.t.Context(), p.mapping)
	if err != nil {
		p.t.Fatal(err)
	}

	return m.LastProcessingResult
}

// A batch is tried once and then as often as the mapping says, and given up,
// after which the shard goes on.
func TestStreamPoller_Retries(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		p := newPollingTest(t, func(req *CreateEventSourceMappingRequest) {
			req.MaximumRetryAttempts = new(2)
		})
		p.function.answer = failing
		p.stream.put("k", "first", "poison")

		batches := slices.Repeat([]string{"first poison"}, 3)
		given := []string{"RetryAttemptsExhausted 000001-000002 after 3"}
		p.after(longAfter, batches, given)

		if got := p.result(); got != resultFailed {
			t.Errorf("LastProcessingResult = %q, want %q", got, resultFailed)
		}

		p.stream.put("k", "next")
		p.after(time.Second, append(batches, "next"), given)

		if got := p.result(); got != resultOK {
			t.Errorf("LastProcessingResult = %q, want %q", got, resultOK)
		}
	})
}

// A batch that is retried without limit is given up once its records are older
// than the mapping keeps them.
func TestStreamPoller_RecordAge(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		p := newPollingTest(t, func(req *CreateEventSourceMappingRequest) {
			req.MaximumRecordAgeInSeconds = new(minRecordAge)
		})
		p.function.answer = failing
		p.stream.put("k", "poison")

		time.Sleep(longAfter)
		synctest.Wait()

		tried := len(p.function.seen())
		want := fmt.Sprintf("RecordAgeExceeded 000001-000001 after %d", tried)

		if got := p.sent.given(); tried < 2 || !slices.Equal(got, []string{want}) {
			t.Errorf("given up = %q after %d invocations, want %q", got, tried, want)
		}
	})
}

// An invocation that does not reach the function does not use up a retry.
func TestStreamPoller_NotReached(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		p := newPollingTest(t, func(req *CreateEventSourceMappingRequest) {
			req.MaximumRetryAttempts = new(0)
		})

		refused := 0
		p.function.answer = func(string) (*invocation, error) {
			refused++
			if refused < 4 {
				return nil, errNoBackend
			}

			return &invocation{}, nil
		}
		p.stream.put("k", "lone")

		p.after(longAfter, slices.Repeat([]string{"lone"}, 4), nil)
	})
}

// Less than a batch waits for the batching window, a full one does not.
func TestStreamPoller_BatchingWindow(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		p := newPollingTest(t, func(req *CreateEventSourceMappingRequest) {
			req.BatchSize = 2
			req.MaximumBatchingWindowInSeconds = 10
		})

		const early, late = "early", "mid late"

		p.stream.put("k", early)

		p.after(9*time.Second, nil, nil)
		p.after(2*time.Second, []string{early}, nil)

		p.stream.put("k", strings.Fields(late)...)
		p.after(time.Second, []string{early, late}, nil)
	})
}

// With a parallelization factor the batches of a shard run at once, and those
// of one partition key one after another.
func TestStreamPoller_Parallelization(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		p := newPollingTest(t, func(req *CreateEventSourceMappingRequest) {
			req.BatchSize = 1
			req.ParallelizationFactor = new(maxParallelization)
		})

		release := make(chan struct{})
		p.function.answer = func(string) (*invocation, error) {
			<-release

			return &invocation{}, nil
		}

		keys := []string{"a", "b", "c", "d", "e", "f", "g", "h"}
		for _, key := range keys {
			p.stream.put(key, key+"1", key+"2")
		}

		time.Sleep(time.Second)
		synctest.Wait()

		first := p.function.seen()
		if len(first) < 2 || slices.ContainsFunc(first, func(batch string) bool { return strings.HasSuffix(batch, "2") }) {
			t.Errorf("running at once = %q, want the first records of several keys", first)
		}

		if got, _ := p.storage.shardProgress(p.mapping, testShard); got.SequenceNumber != "" {
			t.Errorf("checkpoint = %s before anything succeeded", got.SequenceNumber)
		}

		close(release)
		time.Sleep(time.Second)
		synctest.Wait()

		all := p.function.seen()
		for _, key := range keys {
			if i, j := slices.Index(all, key+"1"), slices.Index(all, key+"2"); i < 0 || j < i {
				t.Errorf("records of key %s were invoked at %d and %d", key, i, j)
			}
		}
	})
}

// A storage loaded from what another saved goes on where that one got to.
func TestStreamPoller_Restart(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		p := newPollingTest(t, nil)

		const before = "a b"

		p.stream.put("k", strings.Fields(before)...)
		p.after(time.Second, []string{before}, nil)
		p.poller.stop()

		saved, err := p.storage.MarshalJSON()
		if err != nil {
			t.Fatal(err)
		}

		loaded := NewMemoryStorage("")
		if err := loaded.UnmarshalJSON(saved); err != nil {
			t.Fatal(err)
		}

		p.stream.put("k", "c")
		p.start(loaded)
		p.after(time.Second, []string{before, "c"}, nil)
	})
}

// A change of a mapping takes effect on a batch that is being retried, and a
// disabled mapping stops.
func TestStreamPoller_Update(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		p := newPollingTest(t, nil)
		p.function.answer = failing
		p.stream.put("k", "poison")

		time.Sleep(time.Second)
		p.update(&UpdateEventSourceMappingRequest{Enabled: new(false)})
		synctest.Wait()

		tried := len(p.function.seen())

		time.Sleep(longAfter)
		synctest.Wait()

		if got := len(p.function.seen()); got != tried {
			t.Errorf("a disabled mapping invoked %d more times", got-tried)
		}

		req := &UpdateEventSourceMappingRequest{Enabled: new(true)}
		req.MaximumRetryAttempts = new(0)
		p.update(req)

		time.Sleep(time.Second)
		synctest.Wait()

		if got, want := p.sent.given(), []string{"RetryAttemptsExhausted 000001-000001 after 1"}; !slices.Equal(got, want) {
			t.Errorf("given up = %q, want %q", got, want)
		}
	})
}

func (p *pollingTest) update(req *UpdateEventSourceMappingRequest) {
	p.t.Helper()

	// LastModified, which tells the change, must differ.
	time.Sleep(time.Millisecond)

	if _, err := p.storage.UpdateEventSourceMapping(p.t.Context(), p.mapping, req); err != nil {
		p.t.Fatalf("UpdateEventSourceMapping: %v", err)
	}
}

// A shard is read once its parents are, also the second of a merge.
func TestReadable(t *testing.T) {
	t.Parallel()

	stream := &SourceStream{Shards: []SourceShard{
		// m came of a and b, and o of a shard that is gone.
		{ID: "a"}, {ID: "b"}, {ID: "m", Parents: []string{"a", "b"}}, {ID: "o", Parents: []string{"gone"}},
	}}

	for _, tt := range []struct {
		name string
		done []string
		want []string
	}{
		{"nothing read", nil, []string{"a", "b", "o"}},
		{"one parent read", []string{"a"}, []string{"b", "o"}},
		{"both read", []string{"a", "b"}, []string{"m", "o"}},
	} {
		progress := streamCheckpoint{Shards: map[string]shardCheckpoint{}}
		for _, id := range tt.done {
			progress.Shards[id] = shardCheckpoint{Done: true}
		}

		if got := readable(stream, progress); !slices.Equal(got, tt.want) {
			t.Errorf("%s: readable = %q, want %q", tt.name, got, tt.want)
		}
	}
}

// Which records of a batch are processed again depends on the response, when
// the mapping reports batch item failures.
func TestShardReader_FailedFrom(t *testing.T) {
	t.Parallel()

	reader := &shardReader{mapping: &EventSourceMapping{}}
	reader.mapping.FunctionResponseTypes = []string{"ReportBatchItemFailures"}
	batch := []StreamRecord{{SequenceNumber: "1"}, {SequenceNumber: "2"}, {SequenceNumber: "3"}}

	for _, tt := range []struct {
		name, response string
		want           int
	}{
		{"no response", "", 3},
		{"null", "null", 3},
		{"empty object", "{}", 3},
		{"empty list", `{"batchItemFailures":[]}`, 3},
		{"lowest of the reported", `{"batchItemFailures":[{"itemIdentifier":"3"},{"itemIdentifier":"2"}]}`, 1},
		{"empty identifier", `{"batchItemFailures":[{"itemIdentifier":""}]}`, 0},
		{"misspelled key", `{"batchItemFailures":[{"identifier":"2"}]}`, 0},
		{"unknown identifier", `{"batchItemFailures":[{"itemIdentifier":"9"}]}`, 0},
		{"not an object", `"done"`, 0},
	} {
		if got := reader.failedFrom(&invocation{response: []byte(tt.response)}, batch); got != tt.want {
			t.Errorf("%s: failed from %d, want %d", tt.name, got, tt.want)
		}
	}
}

// A batch is no larger than the payload of an invocation.
func TestBatchLength(t *testing.T) {
	t.Parallel()

	large := StreamRecord{Data: make([]byte, 1024*1024)}
	records := slices.Repeat([]StreamRecord{large}, 10)

	// A mebibyte is four thirds of one in the event, which holds four of them.
	if got := batchLength(records, 10); got != 4 {
		t.Errorf("batch of mebibyte records = %d, want 4", got)
	}

	if got := batchLength([]StreamRecord{{Data: make([]byte, maxPayloadSize)}}, 10); got != 1 {
		t.Errorf("batch of a record too large = %d, want 1", got)
	}
}
