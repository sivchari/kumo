package kinesis

import (
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"sync"
	"testing"

	"github.com/sivchari/kumo/internal/storage"
)

const (
	testStreamName = "test-stream"
	testShardID    = "shardId-000000000000"
)

// TestNewMemoryStorage_Region checks that stream ARNs carry the region of
// AWS_DEFAULT_REGION.
func TestNewMemoryStorage_Region(t *testing.T) {
	t.Setenv("AWS_DEFAULT_REGION", "eu-west-3")

	store := NewMemoryStorage()
	createKinesisTestStream(t, store)

	stream, _, _, err := store.DescribeStream(t.Context(), testStreamName, 0, "")
	if err != nil {
		t.Fatalf("DescribeStream: %v", err)
	}

	if want := "arn:aws:kinesis:eu-west-3:000000000000:stream/" + testStreamName; stream.StreamARN != want {
		t.Errorf("StreamARN = %s, want %s", stream.StreamARN, want)
	}
}

// TestMemoryStorage_Restart checks that a stream, its records and the sequence
// numbers survive a restart of kumo, after a shutdown and after a crash.
func TestMemoryStorage_Restart(t *testing.T) {
	t.Parallel()

	stops := []struct {
		name string
		stop func(t *testing.T, store *MemoryStorage)
	}{
		// The shutdown goes first: FlushSnapshots writes what any storage has
		// scheduled, which would hide a Close that saves nothing.
		{name: "shutdown", stop: func(t *testing.T, store *MemoryStorage) {
			t.Helper()

			if err := New(store).Close(); err != nil {
				t.Fatalf("Close: %v", err)
			}
		}},
		{name: "crash", stop: func(t *testing.T, _ *MemoryStorage) {
			t.Helper()
			storage.FlushSnapshots()

			// SaveNow waits for a write that the flush loop already started.
			if err := storage.SaveNow(t.TempDir(), "barrier", json.RawMessage("{}")); err != nil {
				t.Fatalf("SaveNow: %v", err)
			}
		}},
	}

	for _, tt := range stops {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			store := NewMemoryStorage(WithDataDir(dir))
			createKinesisTestStream(t, store)
			last := putTestRecord(t, store, "before")
			want := testStreamState(t, store)

			tt.stop(t, store)

			restarted := NewMemoryStorage(WithDataDir(dir))
			// A save still pending would race the removal of dir.
			t.Cleanup(func() { _ = restarted.Close() })

			if got := testStreamState(t, restarted); got != want {
				t.Errorf("after the restart:\n%s\nwant:\n%s", got, want)
			}

			if next := putTestRecord(t, restarted, "after"); next <= last {
				t.Errorf("sequence number %s after the restart is not above %s", next, last)
			}
		})
	}
}

// TestGetShardIterator_SequenceNumberAcrossDigits checks that a reader can start
// at a sequence number that has more digits than an earlier one.
func TestGetShardIterator_SequenceNumberAcrossDigits(t *testing.T) {
	t.Parallel()

	store := NewMemoryStorage()
	createKinesisTestStream(t, store)

	numbers := make([]string, 11)
	for i := range numbers {
		numbers[i] = putTestRecord(t, store, strconv.Itoa(i+1))
	}

	got := readTestShard(t, store, ShardIteratorTypeAtSequenceNumber, numbers[9])
	if want := []string{"10", "11"}; !slices.Equal(got, want) {
		t.Errorf("at the tenth record: got %q, want %q", got, want)
	}
}

// TestMemoryStorage_Concurrent checks that producers and consumers working at
// the same time lose no record.
func TestMemoryStorage_Concurrent(t *testing.T) {
	t.Parallel()

	const clients = 100

	store := NewMemoryStorage()
	createKinesisTestStream(t, store)

	// Each operation runs in a wave of its own: the lock of another one would
	// order the goroutines and hide a missing lock from the race detector.
	var wg sync.WaitGroup
	for range clients {
		wg.Go(func() { putTestRecord(t, store, "data") })
	}

	wg.Wait()

	for range clients {
		wg.Go(func() { readTestShard(t, store, ShardIteratorTypeTrimHorizon, "") })
	}

	wg.Wait()

	if got := len(readTestShard(t, store, ShardIteratorTypeTrimHorizon, "")); got != clients {
		t.Errorf("read %d records, want %d", got, clients)
	}
}

func createKinesisTestStream(t *testing.T, store *MemoryStorage) {
	t.Helper()

	shardCount := int32(2)
	if err := store.CreateStream(t.Context(), &CreateStreamRequest{
		StreamName: testStreamName,
		ShardCount: &shardCount,
	}); err != nil {
		t.Fatalf("CreateStream: %v", err)
	}
}

// putTestRecord writes to the first shard, which holds the hash key 0, and
// returns the sequence number.
func putTestRecord(t *testing.T, store *MemoryStorage, data string) string {
	t.Helper()

	_, number, err := store.PutRecord(t.Context(), testStreamName, []byte(data), "pk", "0")
	if err != nil {
		t.Errorf("PutRecord: %v", err)
	}

	return number
}

// readTestShard returns the data of the records in the first shard from the
// given position.
func readTestShard(t *testing.T, store *MemoryStorage, iteratorType ShardIteratorType, number string) []string {
	t.Helper()

	iterator, err := store.GetShardIterator(t.Context(), testStreamName, testShardID, string(iteratorType), number, 0)
	if err != nil {
		t.Errorf("GetShardIterator: %v", err)

		return nil
	}

	records, _, _, err := store.GetRecords(t.Context(), iterator, 0)
	if err != nil {
		t.Errorf("GetRecords: %v", err)
	}

	data := make([]string, len(records))
	for i, r := range records {
		data[i] = string(r.Data)
	}

	return data
}

// testStreamState returns what a client reads back of the test stream.
func testStreamState(t *testing.T, store *MemoryStorage) string {
	t.Helper()

	stream, shards, _, err := store.DescribeStream(t.Context(), testStreamName, 0, "")
	if err != nil {
		t.Fatalf("DescribeStream: %v", err)
	}

	state, err := json.Marshal([]any{stream, shards, readTestShard(t, store, ShardIteratorTypeTrimHorizon, "")})
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}

	return string(state)
}

func expectKinesisErrorCode(t *testing.T, err error, code string) {
	t.Helper()

	var serviceErr *ServiceError
	if !errors.As(err, &serviceErr) {
		t.Fatalf("got err %v, want ServiceError code %s", err, code)
	}

	if serviceErr.Code != code {
		t.Fatalf("got ServiceError code %s, want %s", serviceErr.Code, code)
	}
}
