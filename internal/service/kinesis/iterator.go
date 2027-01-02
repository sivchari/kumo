package kinesis

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"slices"
	"sync/atomic"
	"time"
)

const (
	shardIteratorExpiration = 5 * time.Minute

	// The most records, and bytes of data and partition keys, that one
	// GetRecords call returns. A single record can be larger than the bytes.
	maxRecordsPerGet = 10000
	maxBytesPerGet   = 10 << 20
)

// shardIterator is what a shard iterator string carries. Nothing is stored for
// an iterator, so it can be used again until it expires.
type shardIterator struct {
	Stream string `json:"stream"`
	Shard  string `json:"shard"`
	// Key tells the shard from one of the same name in a recreated stream.
	Key uint64 `json:"key"`
	// Position is the counter that the first record to read is at least at.
	Position uint64 `json:"position"`
	// Since is the time in milliseconds of an AT_TIMESTAMP iterator that has
	// not reached a record yet.
	Since  *int64    `json:"since,omitempty"`
	Issued time.Time `json:"issued"`
}

func (it *shardIterator) encode() (string, error) {
	data, err := json.Marshal(it)
	if err != nil {
		return "", fmt.Errorf("failed to encode shard iterator: %w", err)
	}

	return base64.StdEncoding.EncodeToString(data), nil
}

// decodeShardIterator reads a shard iterator, refusing one that was never
// issued or has expired.
func decodeShardIterator(s string, now time.Time) (shardIterator, error) {
	var it shardIterator

	data, err := base64.StdEncoding.DecodeString(s)
	if err != nil || json.Unmarshal(data, &it) != nil || it.Stream == "" || it.Issued.IsZero() {
		return shardIterator{}, &ServiceError{Code: errInvalidArgument, Message: "Invalid shard iterator"}
	}

	if now.Sub(it.Issued) > shardIteratorExpiration {
		return shardIterator{}, &ServiceError{Code: errExpiredIterator, Message: "Shard iterator has expired"}
	}

	return it, nil
}

// GetShardIterator returns an iterator for a position in a shard. The starting
// sequence number is read by the sequence number types only, and at, in seconds
// since the Unix epoch, by AT_TIMESTAMP only.
func (s *MemoryStorage) GetShardIterator(_ context.Context, streamName, shardID, iteratorType, startingSeqNum string, at float64) (string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	shardData, err := s.shardLocked(streamName, shardID)
	if err != nil {
		return "", err
	}

	it := shardIterator{Stream: streamName, Shard: shardID, Key: shardKey(shardData.Shard), Issued: time.Now()}

	switch ShardIteratorType(iteratorType) {
	case ShardIteratorTypeTrimHorizon:
	case ShardIteratorTypeLatest:
		it.Position = atomic.LoadUint64(&s.SequenceCounter) + 1
	case ShardIteratorTypeAtSequenceNumber, ShardIteratorTypeAfterSequenceNumber:
		it.Position, err = s.checkSequenceNumberLocked(shardData.Shard, startingSeqNum)
		if err != nil {
			return "", err
		}

		if ShardIteratorType(iteratorType) == ShardIteratorTypeAfterSequenceNumber {
			it.Position++
		}
	case ShardIteratorTypeAtTimestamp:
		since := int64(math.Round(at * millisPerSecond))
		it.Since = &since
	default:
		return "", &ServiceError{Code: errInvalidArgument, Message: "Invalid ShardIteratorType"}
	}

	return it.encode()
}

// GetRecords returns up to limit records from the position of an iterator, the
// iterator for the records after them, and how far in time they are behind the
// latest one. A closed shard whose records were all read has no next iterator.
func (s *MemoryStorage) GetRecords(_ context.Context, iterator string, limit int32) ([]*Record, string, int64, error) {
	now := time.Now()

	it, err := decodeShardIterator(iterator, now)
	if err != nil {
		return nil, "", 0, err
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	shardData, err := s.shardLocked(it.Stream, it.Shard)
	if err != nil {
		return nil, "", 0, err
	}

	if shardKey(shardData.Shard) != it.Key {
		return nil, "", 0, &ServiceError{Code: errResourceNotFound, Message: "Shard not found"}
	}

	retention := s.Streams[it.Stream].Stream.retention()
	start := max(firstRetained(shardData.Records, now.Add(-retention)), findRecord(shardData.Records, it.Position))

	if it.Since != nil {
		for start < len(shardData.Records) && shardData.Records[start].ApproximateArrivalTimestamp.UnixMilli() < *it.Since {
			start++
		}

		// Records arrive in order, so none before a time that has passed is
		// left to skip once the end is reached.
		if start == len(shardData.Records) && start > 0 && *it.Since <= now.UnixMilli() {
			it.Position, it.Since = counterOf(shardData.Records[start-1].SequenceNumber)+1, nil
		}
	}

	end := pageEnd(shardData.Records, start, limit)
	records := slices.Clone(shardData.Records[start:end])

	var millisBehind int64

	if len(records) > 0 {
		last := records[len(records)-1]
		it.Position, it.Since = counterOf(last.SequenceNumber)+1, nil

		// Zero means that there is nothing left to read.
		if end < len(shardData.Records) {
			millisBehind = max(now.Sub(last.ApproximateArrivalTimestamp).Milliseconds(), 1)
		}
	}

	if !shardData.Shard.open() && end == len(shardData.Records) {
		return records, "", millisBehind, nil
	}

	it.Issued = now

	next, err := it.encode()
	if err != nil {
		return nil, "", 0, err
	}

	return records, next, millisBehind, nil
}

// ChildShards returns the shards that the shard was split or merged into.
func (s *MemoryStorage) ChildShards(_ context.Context, streamName, shardID string) ([]ChildShard, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	sd, err := s.streamLocked(streamName)
	if err != nil {
		return nil, err
	}

	return sd.childShards(shardID), nil
}

// childShards returns the shards that the shard was split or merged into.
func (sd *StreamData) childShards(shardID string) []ChildShard {
	var children []ChildShard

	for _, id := range slices.Sorted(maps.Keys(sd.Shards)) {
		shard := sd.Shards[id].Shard
		if shard.ParentShardID != shardID && shard.AdjacentParentShardID != shardID {
			continue
		}

		parents := []string{shard.ParentShardID}
		if shard.AdjacentParentShardID != "" {
			parents = append(parents, shard.AdjacentParentShardID)
		}

		children = append(children, ChildShard{ShardID: id, ParentShards: parents, HashKeyRange: shard.HashKeyRange})
	}

	return children
}

// pageEnd returns the position after the last record of a page that starts at
// start and holds up to limit records, or the most when limit is zero.
func pageEnd(records []*Record, start int, limit int32) int {
	size := maxRecordsPerGet
	if limit > 0 {
		size = min(int(limit), maxRecordsPerGet)
	}

	end, bytes := start, 0
	for end < len(records) && end-start < size {
		bytes += len(records[end].Data) + len(records[end].PartitionKey)
		if bytes > maxBytesPerGet && end > start {
			break
		}

		end++
	}

	return end
}
