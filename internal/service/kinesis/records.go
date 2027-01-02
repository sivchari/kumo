package kinesis

import (
	"context"
	"fmt"
	"maps"
	"math/big"
	"slices"
	"time"
	"unicode/utf8"
)

const (
	maxRecordsPerPut = 500
	// maxBytesPerPut bounds the data and partition keys of one PutRecords call.
	maxBytesPerPut = 10 << 20

	maxPartitionKeyLength = 256

	// The range of MaxRecordSizeInKiB, which bounds the data of one record.
	defaultMaxRecordSizeKiB = 1024
	maxMaxRecordSizeKiB     = 10240

	// distributionAuto is the record distribution strategy under which Kinesis
	// places records itself and a partition key is not needed.
	distributionAuto             = "AUTO"
	distributionUserPartitionKey = "USER_PARTITION_KEY"

	bytesPerKiB = 1024
)

// PutRecord puts a single record to a stream.
func (s *MemoryStorage) PutRecord(_ context.Context, streamName string, data []byte, partitionKey, explicitHashKey string) (string, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	sd, err := s.streamLocked(streamName)
	if err != nil {
		return "", "", err
	}

	entry := PutRecordsRequestEntry{Data: data, PartitionKey: partitionKey, ExplicitHashKey: explicitHashKey}

	hashKey, err := checkRecord(sd.Stream, entry)
	if err != nil {
		return "", "", err
	}

	shardID, seqNum := s.appendRecordLocked(sd, entry, hashKey)

	s.saveLocked()

	return shardID, seqNum, nil
}

// PutRecords puts multiple records to a stream. A request with an entry that is
// not valid is refused as a whole, so no entry of an accepted one fails.
func (s *MemoryStorage) PutRecords(_ context.Context, streamName string, records []PutRecordsRequestEntry) ([]PutRecordsResultEntry, int32, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	sd, err := s.streamLocked(streamName)
	if err != nil {
		return nil, 0, err
	}

	hashKeys, err := checkRecords(sd.Stream, records)
	if err != nil {
		return nil, 0, err
	}

	results := make([]PutRecordsResultEntry, len(records))
	for i, entry := range records {
		results[i].ShardID, results[i].SequenceNumber = s.appendRecordLocked(sd, entry, hashKeys[i])
	}

	s.saveLocked()

	return results, 0, nil
}

// checkRecords returns the hash keys of the entries of a PutRecords request.
func checkRecords(stream *Stream, records []PutRecordsRequestEntry) ([]string, error) {
	if len(records) == 0 || len(records) > maxRecordsPerPut {
		return nil, &ServiceError{
			Code:    errValidation,
			Message: fmt.Sprintf("Records must hold between 1 and %d entries", maxRecordsPerPut),
		}
	}

	hashKeys := make([]string, len(records))
	total := 0

	for i, entry := range records {
		hashKey, err := checkRecord(stream, entry)
		if err != nil {
			return nil, err
		}

		hashKeys[i] = hashKey
		total += len(entry.Data) + len(entry.PartitionKey)
	}

	if total > maxBytesPerPut {
		return nil, &ServiceError{
			Code:    errInvalidArgument,
			Message: fmt.Sprintf("Records size %d exceeds %d bytes", total, maxBytesPerPut),
		}
	}

	return hashKeys, nil
}

// checkRecord returns the hash key that places a record, which is empty when
// the stream places its records itself.
func checkRecord(stream *Stream, entry PutRecordsRequestEntry) (string, error) {
	if maxSize := int(stream.MaxRecordSizeInKiB) * bytesPerKiB; len(entry.Data) > maxSize {
		return "", &ServiceError{
			Code:    errValidation,
			Message: fmt.Sprintf("Data size %d exceeds %d bytes", len(entry.Data), maxSize),
		}
	}

	auto := stream.RecordDistributionStrategy == distributionAuto
	length := utf8.RuneCountInString(entry.PartitionKey)

	if length > maxPartitionKeyLength || (length == 0 && !auto) {
		return "", &ServiceError{Code: errInvalidArgument, Message: "Invalid PartitionKey"}
	}

	switch {
	case auto:
		return "", nil
	case entry.ExplicitHashKey == "":
		return computeHashKey(entry.PartitionKey), nil
	case isValidExplicitHashKey(entry.ExplicitHashKey):
		return entry.ExplicitHashKey, nil
	default:
		return "", &ServiceError{Code: errInvalidArgument, Message: "Invalid ExplicitHashKey"}
	}
}

// appendRecordLocked stores a record that passed checkRecord and returns where
// it went.
func (s *MemoryStorage) appendRecordLocked(sd *StreamData, entry PutRecordsRequestEntry, hashKey string) (string, string) {
	shardID := s.placeRecordLocked(sd, hashKey)
	shardData := sd.Shards[shardID]
	now := time.Now()

	trimExpired(shardData, now.Add(-sd.Stream.retention()))

	seqNum := s.nextSequenceNumber(shardKey(shardData.Shard))
	shardData.Records = append(shardData.Records, &Record{
		Data:                        entry.Data,
		PartitionKey:                entry.PartitionKey,
		SequenceNumber:              seqNum,
		ApproximateArrivalTimestamp: now,
		EncryptionType:              sd.Stream.EncryptionType,
	})

	return shardID, seqNum
}

// placeRecordLocked returns the shard whose hash key range holds hashKey, or
// each shard in turn when there is no hash key. The ranges of a stream cover
// every hash key that checkRecord lets through.
func (s *MemoryStorage) placeRecordLocked(sd *StreamData, hashKey string) string {
	if hashKey == "" {
		ids := slices.Sorted(maps.Keys(sd.Shards))

		return ids[s.SequenceCounter%uint64(len(ids))]
	}

	want, _ := new(big.Int).SetString(hashKey, 10)

	for shardID, shardData := range sd.Shards {
		start, _ := new(big.Int).SetString(shardData.Shard.HashKeyRange.StartingHashKey, 10)
		end, _ := new(big.Int).SetString(shardData.Shard.HashKeyRange.EndingHashKey, 10)

		if want.Cmp(start) >= 0 && want.Cmp(end) <= 0 {
			return shardID
		}
	}

	return ""
}

func isValidExplicitHashKey(hashKey string) bool {
	for _, r := range hashKey {
		if r < '0' || r > '9' {
			return false
		}
	}

	if len(hashKey) > 1 && hashKey[0] == '0' {
		return false
	}

	value, ok := new(big.Int).SetString(hashKey, 10)
	maxHashKey, _ := new(big.Int).SetString(maxHashKeyString, 10)

	return ok && value.Cmp(maxHashKey) <= 0
}
