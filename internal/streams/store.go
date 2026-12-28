// Package streams provides a shared event store for DynamoDB Streams.
// Both the dynamodb service (producer) and the dynamodbstreams service
// (consumer) reference this package to avoid circular imports.
package streams

import (
	"cmp"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"
)

// OperationType represents the type of DynamoDB stream event.
type OperationType string

// Operation type constants.
const (
	OperationTypeInsert OperationType = "INSERT"
	OperationTypeModify OperationType = "MODIFY"
	OperationTypeRemove OperationType = "REMOVE"
)

// Stream status constants.
const (
	StreamStatusEnabled  = "ENABLED"
	StreamStatusDisabled = "DISABLED"
)

// AttributeValue mirrors DynamoDB's AttributeValue for stream records.
// We use a simplified representation to avoid importing the dynamodb package.
//
//nolint:tagliatelle // AWS DynamoDB uses PascalCase attribute type fields.
type AttributeValue struct {
	S    *string                    `json:"S,omitempty"`
	N    *string                    `json:"N,omitempty"`
	B    []byte                     `json:"B,omitempty"`
	SS   []string                   `json:"SS,omitempty"`
	NS   []string                   `json:"NS,omitempty"`
	BS   [][]byte                   `json:"BS,omitempty"`
	M    map[string]*AttributeValue `json:"M,omitempty"`
	L    []*AttributeValue          `json:"L,omitempty"`
	NULL *bool                      `json:"NULL,omitempty"`
	BOOL *bool                      `json:"BOOL,omitempty"`
}

// Identity is who made a change that no request made.
type Identity struct {
	PrincipalID string
	Type        string
}

// StreamRecord represents a single change event in a DynamoDB stream.
type StreamRecord struct {
	EventID        string
	EventName      OperationType
	EventVersion   string
	EventSource    string
	AwsRegion      string
	StreamViewType string
	TableName      string
	StreamARN      string
	Keys           map[string]AttributeValue
	NewImage       map[string]AttributeValue
	OldImage       map[string]AttributeValue
	SequenceNumber string
	CreatedAt      time.Time
	SizeBytes      int64
	// UserIdentity is set for a deletion by Time to Live only.
	UserIdentity *Identity
}

// StreamInfo holds metadata about a stream.
type StreamInfo struct {
	StreamARN      string
	TableName      string
	StreamViewType string
	StreamLabel    string
	StreamStatus   string
	KeySchema      []KeySchemaElement
	CreationTime   time.Time
}

// KeySchemaElement represents a key schema element.
type KeySchemaElement struct {
	AttributeName string
	KeyType       string // HASH or RANGE
}

// ShardInfo holds metadata about a shard within a stream.
type ShardInfo struct {
	ShardID                  string
	ParentShardID            string
	SequenceNumberRangeStart string
	// SequenceNumberRangeEnd is empty while the shard takes records.
	SequenceNumberRangeEnd string
}

// Position is where a reader stands in a shard: before the records whose
// sequence number is greater than SequenceNumber, or equal to it when
// Inclusive. The zero value stands before every record.
type Position struct {
	SequenceNumber string
	Inclusive      bool
}

// Store is a global, concurrency-safe store for DynamoDB stream events.
// DynamoDB storage writes events here; DynamoDB Streams reads them.
type Store struct {
	mu           sync.RWMutex
	streams      map[string]*streamData // keyed by streamARN
	lastSequence int64
}

type streamData struct {
	info   StreamInfo
	shards []*shardData
}

type shardData struct {
	info    ShardInfo
	records []*StreamRecord
}

// Global is the default global Store instance shared between
// the dynamodb and dynamodbstreams services.
var Global = NewStore()

// NewStore creates a new Store.
func NewStore() *Store {
	return &Store{
		streams: make(map[string]*streamData),
	}
}

// RegisterStream registers a stream for a table. It leaves a stream that is
// enabled under the same ARN as it is.
func (s *Store) RegisterStream(info *StreamInfo) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if sd, exists := s.streams[info.StreamARN]; exists && sd.info.StreamStatus != StreamStatusDisabled {
		return
	}

	s.streams[info.StreamARN] = &streamData{
		info: *info,
		shards: []*shardData{{info: ShardInfo{
			ShardID:                  shardID(info.StreamARN),
			SequenceNumberRangeStart: s.nextSequenceNumber(),
		}}},
	}
}

// shardID returns the ID of the only shard of a stream, in the shape of AWS
// shard IDs, which SDKs require to be 28 to 65 characters long. It follows from
// the ARN alone, so it survives a restart and no other stream has it: a consumer
// that finished the shard of a deleted table does not skip that of its successor.
func shardID(streamARN string) string {
	sum := sha256.Sum256([]byte(streamARN))

	return fmt.Sprintf("shardId-%020d-%08x", binary.BigEndian.Uint64(sum[:8]), sum[8:12])
}

// DisableStream closes the stream to new records. What it holds stays readable.
func (s *Store) DisableStream(streamARN string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	sd, exists := s.streams[streamARN]
	if !exists || sd.info.StreamStatus == StreamStatusDisabled {
		return
	}

	sd.info.StreamStatus = StreamStatusDisabled

	for _, sh := range sd.shards {
		sh.info.SequenceNumberRangeEnd = sh.latest()
	}
}

// ListStreams returns every stream, ordered by ARN.
func (s *Store) ListStreams() []StreamInfo {
	s.mu.RLock()
	defer s.mu.RUnlock()

	listed := make([]StreamInfo, 0, len(s.streams))
	for _, arn := range slices.Sorted(maps.Keys(s.streams)) {
		listed = append(listed, s.streams[arn].info)
	}

	return listed
}

// PutRecord adds a stream record, numbering, dating and sizing it. Called by
// DynamoDB storage on item mutations.
func (s *Store) PutRecord(record *StreamRecord) {
	s.mu.Lock()
	defer s.mu.Unlock()

	sd, exists := s.streams[record.StreamARN]
	if !exists || sd.info.StreamStatus == StreamStatusDisabled {
		return
	}

	record.SequenceNumber = s.nextSequenceNumber()
	record.CreatedAt = time.Now()
	record.EventVersion = "1.1"
	record.EventSource = "aws:dynamodb"
	record.SizeBytes = itemSize(record.Keys) + itemSize(record.NewImage) + itemSize(record.OldImage)

	activeShard := sd.shards[len(sd.shards)-1]
	activeShard.records = append(activeShard.records, record)
}

// DescribeStream returns stream info and shard list for the given ARN.
func (s *Store) DescribeStream(streamARN string) (*StreamInfo, []ShardInfo, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	sd, exists := s.streams[streamARN]
	if !exists {
		return nil, nil, fmt.Errorf("stream not found: %s", streamARN)
	}

	shards := make([]ShardInfo, len(sd.shards))
	for i, sh := range sd.shards {
		shards[i] = sh.info
	}

	info := sd.info

	return &info, shards, nil
}

// maxReadBytes is the most record data that one call of Records returns.
const maxReadBytes = 1 << 20

// Records returns up to limit records of a shard from the position, and fewer
// when their sizes would add up to more than 1 MB. A first record larger than
// that is returned alone, so that a reader always moves on. closed reports that
// the shard takes no more records and none are left after these.
func (s *Store) Records(streamARN, shardID string, from Position, limit int) (records []*StreamRecord, closed bool, err error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	sh, err := s.shard(streamARN, shardID)
	if err != nil {
		return nil, false, err
	}

	start, found := slices.BinarySearchFunc(sh.records, from.SequenceNumber,
		func(record *StreamRecord, sequence string) int {
			return compareSequenceNumbers(record.SequenceNumber, sequence)
		})
	if found && !from.Inclusive {
		start++
	}

	end := start

	for size := int64(0); end < len(sh.records) && end-start < limit; end++ {
		size += sh.records[end].SizeBytes
		if size > maxReadBytes && end > start {
			break
		}
	}

	return slices.Clone(sh.records[start:end]), sh.info.SequenceNumberRangeEnd != "" && end == len(sh.records), nil
}

// LatestPosition returns the position after every record the shard holds.
func (s *Store) LatestPosition(streamARN, shardID string) (Position, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	sh, err := s.shard(streamARN, shardID)
	if err != nil {
		return Position{}, err
	}

	return Position{SequenceNumber: sh.latest()}, nil
}

// PositionAt returns the position before the first record written at or after
// the instant.
func (s *Store) PositionAt(streamARN, shardID string, instant time.Time) (Position, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	sh, err := s.shard(streamARN, shardID)
	if err != nil {
		return Position{}, err
	}

	for _, record := range sh.records {
		if !record.CreatedAt.Before(instant) {
			return Position{SequenceNumber: record.SequenceNumber, Inclusive: true}, nil
		}
	}

	return Position{SequenceNumber: sh.latest()}, nil
}

func (s *Store) shard(streamARN, shardID string) (*shardData, error) {
	sd, exists := s.streams[streamARN]
	if !exists {
		return nil, fmt.Errorf("stream not found: %s", streamARN)
	}

	for _, sh := range sd.shards {
		if sh.info.ShardID == shardID {
			return sh, nil
		}
	}

	return nil, fmt.Errorf("shard not found: %s", shardID)
}

// latest returns the sequence number of the newest record, or the one the shard
// starts at.
func (sh *shardData) latest() string {
	if len(sh.records) == 0 {
		return sh.info.SequenceNumberRangeStart
	}

	return sh.records[len(sh.records)-1].SequenceNumber
}

// nextSequenceNumber follows the clock, so that numbers handed out after a
// restart are greater than the ones a consumer saved before it.
func (s *Store) nextSequenceNumber() string {
	s.lastSequence = max(s.lastSequence+1, time.Now().UnixNano())

	return fmt.Sprintf("%021d", s.lastSequence)
}

// compareSequenceNumbers orders two decimal numbers of any width.
func compareSequenceNumbers(a, b string) int {
	a, b = strings.TrimLeft(a, "0"), strings.TrimLeft(b, "0")

	return cmp.Or(cmp.Compare(len(a), len(b)), strings.Compare(a, b))
}
