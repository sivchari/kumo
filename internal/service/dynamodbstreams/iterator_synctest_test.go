package dynamodbstreams

import (
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/sivchari/kumo/internal/streams"
)

// onlyShard returns the ID of the one shard of the stream.
func onlyShard(t *testing.T, store *streams.Store, arn string) string {
	t.Helper()

	_, shards, err := store.DescribeStream(arn)
	if err != nil {
		t.Fatal(err)
	}

	return shards[0].ShardID
}

// A shard iterator is accepted until its lifetime ends, and each answer comes
// with one that has a lifetime of its own, so a consumer can keep polling.
func TestGetRecords_IteratorLifetime(t *testing.T) {
	t.Parallel()

	const arn = "arn:aws:dynamodb:us-east-1:000000000000:table/test-table/stream/2000-01-01T00:00:00.000"

	synctest.Test(t, func(t *testing.T) {
		// A store of its own, as streams.Global is shared by the process.
		store := streams.NewStore()
		store.RegisterStream(&streams.StreamInfo{
			StreamARN:      arn,
			TableName:      "test-table",
			StreamViewType: "NEW_AND_OLD_IMAGES",
			StreamStatus:   "ENABLED",
		})

		storage := NewMemoryStorage(store)

		iterator, err := storage.GetShardIterator(arn, onlyShard(t, store, arn), "TRIM_HORIZON", "")
		if err != nil {
			t.Fatalf("GetShardIterator: %v", err)
		}

		// The lifetime DynamoDB documents.
		const lifetime = 15 * time.Minute

		for range 2 {
			time.Sleep(lifetime)

			_, next, err := storage.GetRecords(iterator, 0)
			if err != nil || next == nil {
				t.Fatalf("GetRecords at the end of the lifetime = %v, %v", next, err)
			}

			iterator = *next
		}

		time.Sleep(lifetime + time.Nanosecond)

		if _, _, err := storage.GetRecords(iterator, 0); err == nil || !strings.Contains(err.Error(), "expired") {
			t.Errorf("GetRecords after the lifetime = %v, want an expired iterator", err)
		}
	})
}
