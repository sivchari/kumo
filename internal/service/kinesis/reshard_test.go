package kinesis

import (
	"math/big"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// openRanges returns the open shards of the test stream and fails when their
// hash key ranges do not cover every hash key exactly once.
func openRanges(t *testing.T, store *MemoryStorage) []*Shard {
	t.Helper()

	open := store.Streams[testStreamName].openShards()
	next := big.NewInt(0)

	for _, shard := range open {
		start, end := shard.hashKeys()
		if start.Cmp(next) != 0 {
			t.Fatalf("%s starts at %s, want %s", shard.ShardID, start, next)
		}

		next = new(big.Int).Add(end, big.NewInt(1))
	}

	if want := new(big.Int).Lsh(big.NewInt(1), 128); next.Cmp(want) != 0 {
		t.Fatalf("the open shards end before %s", next)
	}

	return open
}

// Every reshard leaves equal shards that cover all hash keys, and every shard
// it adds names parents that cover the shard's own range, which is what a
// consumer orders its reads by.
func TestUpdateShardCount_Lineage(t *testing.T) {
	t.Parallel()

	store := NewMemoryStorage()
	createKinesisTestStream(t, store)

	for _, target := range []int32{3, 6, 4, 2, 3, 5, 10, 5, 3, 2, 1, 2, 4, 7} {
		if _, err := store.UpdateShardCount(t.Context(), testStreamName, target); err != nil {
			t.Fatalf("reshard to %d: %v", target, err)
		}

		open := openRanges(t, store)
		if len(open) != int(target) || store.Streams[testStreamName].Stream.OpenShardCount != target {
			t.Fatalf("reshard to %d left %d open shards", target, len(open))
		}

		// The shards are equal but for what rounding leaves over.
		size := new(big.Int).Lsh(big.NewInt(1), 128)
		size.Div(size, big.NewInt(int64(target)))

		for _, shard := range open {
			start, end := shard.hashKeys()
			off := new(big.Int).Sub(new(big.Int).Sub(end, start), size)

			if off.Abs(off).Cmp(big.NewInt(boundarySlack)) > 0 {
				t.Fatalf("reshard to %d: %s holds %s keys off an equal share", target, shard.ShardID, off)
			}
		}
	}

	checkLineage(t, store.Streams[testStreamName])
}

func checkLineage(t *testing.T, sd *StreamData) {
	t.Helper()

	for id, data := range sd.Shards {
		shard := data.Shard
		if shard.ParentShardID == "" {
			continue
		}

		start, end := shard.hashKeys()
		low, high := sd.Shards[shard.ParentShardID].Shard.hashKeys()

		if adjacent := shard.AdjacentParentShardID; adjacent != "" {
			otherLow, otherHigh := sd.Shards[adjacent].Shard.hashKeys()
			if otherLow.Cmp(low) < 0 {
				low = otherLow
			}

			if otherHigh.Cmp(high) > 0 {
				high = otherHigh
			}
		}

		if start.Cmp(low) < 0 || end.Cmp(high) > 0 {
			t.Errorf("%s covers %s-%s, outside its parents' %s-%s", id, start, end, low, high)
		}
	}
}

// A ShardFilter lists the shards that were open at a time, or since, which a
// consumer that starts behind a reshard asks for.
func TestListShards_FilterByTime(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		store := NewMemoryStorage()
		created, merged := mergeThenSplit(t, store)
		at := func(when time.Time) *timestamp {
			ts := newTimestamp(when)

			return &ts
		}

		tests := []struct {
			filter ShardFilter
			want   string
		}{
			{ShardFilter{}, "0 1 2 3 4"},
			{ShardFilter{Type: shardFilterAtTrimHorizon}, "0 1"},
			{ShardFilter{Type: shardFilterFromTrimHorizon}, "0 1 2 3 4"},
			{ShardFilter{Type: shardFilterAtLatest}, "3 4"},
			{ShardFilter{Type: shardFilterAtTimestamp, Timestamp: at(created.Add(-time.Hour))}, "0 1"},
			{ShardFilter{Type: shardFilterAtTimestamp, Timestamp: at(merged.Add(time.Minute))}, "2"},
			{ShardFilter{Type: shardFilterFromTimestamp, Timestamp: at(merged.Add(time.Minute))}, "2 3 4"},
		}

		for _, tt := range tests {
			shards, _, err := store.ListFilteredShards(t.Context(), testStreamName, "", 0, tt.filter)
			if err != nil {
				t.Fatal(err)
			}

			if got := shardNumbers(shards); got != tt.want {
				t.Errorf("%+v lists %q, want %q", tt.filter, got, tt.want)
			}
		}

		// A day later the parents of the first merge hold no records.
		time.Sleep(23*time.Hour + time.Minute)

		shards, _, err := store.ListFilteredShards(t.Context(), testStreamName, "", 0, ShardFilter{Type: shardFilterAtTrimHorizon})
		if err != nil {
			t.Fatal(err)
		}

		if got := shardNumbers(shards); got != "2" {
			t.Errorf("AT_TRIM_HORIZON lists %q after the retention period, want \"2\"", got)
		}
	})
}

// mergeThenSplit creates the test stream, merges its two shards an hour later
// and splits their child an hour after that. It returns when the stream was
// created and when the shards were merged.
func mergeThenSplit(t *testing.T, store *MemoryStorage) (time.Time, time.Time) {
	t.Helper()
	createKinesisTestStream(t, store)

	created := time.Now()

	time.Sleep(time.Hour)

	if err := store.MergeShards(t.Context(), testStreamName, testShardID, "shardId-000000000001"); err != nil {
		t.Fatal(err)
	}

	merged := time.Now()

	time.Sleep(time.Hour)

	if err := store.SplitShard(t.Context(), testStreamName, "shardId-000000000002", "1000"); err != nil {
		t.Fatal(err)
	}

	return created, merged
}

// shardNumbers returns the shard IDs without their common part.
func shardNumbers(shards []*Shard) string {
	numbers := make([]string, len(shards))
	for i, shard := range shards {
		numbers[i] = strings.TrimLeft(strings.TrimPrefix(shard.ShardID, "shardId-"), "0")
		if numbers[i] == "" {
			numbers[i] = "0"
		}
	}

	return strings.Join(numbers, " ")
}
