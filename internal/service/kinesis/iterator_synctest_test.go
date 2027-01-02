package kinesis

import (
	"testing"
	"testing/synctest"
	"time"
)

// TestGetRecords_IteratorLifetime checks that each shard iterator, the next one
// of a poll included, is accepted for 5 minutes from its creation.
func TestGetRecords_IteratorLifetime(t *testing.T) {
	t.Parallel()

	const lifetime = 5 * time.Minute

	synctest.Test(t, func(t *testing.T) {
		store := NewMemoryStorage()
		createKinesisTestStream(t, store)

		iterator, err := store.GetShardIterator(t.Context(), testStreamName, testShardID,
			string(ShardIteratorTypeTrimHorizon), "", 0)
		if err != nil {
			t.Fatalf("GetShardIterator: %v", err)
		}

		for _, name := range []string{"first poll", "next poll"} {
			time.Sleep(lifetime)

			_, next, _, err := store.GetRecords(t.Context(), iterator, 0)
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}

			iterator = next
		}

		time.Sleep(lifetime + time.Nanosecond)

		_, _, _, err = store.GetRecords(t.Context(), iterator, 0)
		expectKinesisErrorCode(t, err, errExpiredIterator)
	})
}
