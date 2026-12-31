package kinesis

import (
	"slices"
	"testing"
)

const iteratorTestShardID = "shardId-000000000000"

// readFromShardStart puts the records into a new shard and reads them with an
// iterator at its StartingSequenceNumber, which ListShards reports and no
// record has. The hash key 0 belongs to the first shard.
func readFromShardStart(t *testing.T, iteratorType ShardIteratorType, data []string) []string {
	t.Helper()

	store := NewMemoryStorage()
	createKinesisTestStream(t, store)

	shards, _, err := store.ListShards(t.Context(), testStreamName, "", 0)
	if err != nil {
		t.Fatalf("ListShards: %v", err)
	}

	for _, d := range data {
		if _, _, err := store.PutRecord(t.Context(), testStreamName, []byte(d), "pk", "0"); err != nil {
			t.Fatalf("PutRecord: %v", err)
		}
	}

	iterator, err := store.GetShardIterator(t.Context(), testStreamName, iteratorTestShardID, string(iteratorType),
		shards[0].SequenceNumberRange.StartingSequenceNumber, 0)
	if err != nil {
		t.Fatalf("GetShardIterator: %v", err)
	}

	records, _, _, err := store.GetRecords(t.Context(), iterator, 0)
	if err != nil {
		t.Fatalf("GetRecords: %v", err)
	}

	got := make([]string, 0, len(records))
	for _, r := range records {
		got = append(got, string(r.Data))
	}

	return got
}

func TestShardIteratorAtShardStartReadsEveryRecord(t *testing.T) {
	t.Parallel()

	want := []string{"first", "second"}

	for _, iteratorType := range []ShardIteratorType{ShardIteratorTypeAtSequenceNumber, ShardIteratorTypeAfterSequenceNumber} {
		if got := readFromShardStart(t, iteratorType, want); !slices.Equal(got, want) {
			t.Errorf("%s: got %q, want %q", iteratorType, got, want)
		}
	}
}

// TestShardIteratorAtStartOfEmptyShard panicked in GetRecords.
func TestShardIteratorAtStartOfEmptyShard(t *testing.T) {
	t.Parallel()

	for _, iteratorType := range []ShardIteratorType{ShardIteratorTypeAtSequenceNumber, ShardIteratorTypeAfterSequenceNumber} {
		if got := readFromShardStart(t, iteratorType, nil); len(got) != 0 {
			t.Errorf("%s: got %q, want no records", iteratorType, got)
		}
	}
}

// TestShardIteratorRefusesSequenceNumberNeverIssued uses a number kept from
// before kumo restarted without its data, and values that are no number.
func TestShardIteratorRefusesSequenceNumberNeverIssued(t *testing.T) {
	t.Parallel()

	store := NewMemoryStorage()
	createKinesisTestStream(t, store)

	for _, iteratorType := range []ShardIteratorType{ShardIteratorTypeAtSequenceNumber, ShardIteratorTypeAfterSequenceNumber} {
		for _, number := range []string{"000000000000000000099", "99", "", "first"} {
			_, err := store.GetShardIterator(t.Context(), testStreamName, iteratorTestShardID, string(iteratorType), number, 0)
			expectKinesisErrorCode(t, err, errInvalidArgument)
		}
	}
}
