package kinesis

import (
	"context"
	"crypto/md5" //nolint:gosec // MD5 used for partition key hashing, not security
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/big"
	"os"
	"sort"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/sivchari/kumo/internal/service"
	"github.com/sivchari/kumo/internal/storage"
)

// Error codes.
const (
	errResourceNotFound = "ResourceNotFoundException"
	errResourceInUse    = "ResourceInUseException"
	errInvalidArgument  = "InvalidArgumentException"
	errExpiredIterator  = "ExpiredIteratorException"
	errValidation       = "ValidationException"
	errExpiredNextToken = "ExpiredNextTokenException"

	msgStreamNotFound = "Stream not found"
)

// Default values.
const (
	defaultRegion           = "us-east-1"
	defaultShardCount       = 1
	defaultRetentionHours   = 24
	maxRecordsPerGet        = 10000
	maxStreamNameLength     = 128
	shardIteratorExpiration = 5 * time.Minute
	maxHashKeyString        = "340282366920938463463374607431768211455"
)

// The most items one response of each list call holds, which is also how many
// it holds when the request names no number.
const (
	maxListedStreams        = 100
	maxDescribeStreamShards = 100
	maxListedShards         = 1000
)

const (
	streamModeOnDemand    = "ON_DEMAND"
	streamModeProvisioned = "PROVISIONED"
)

// Storage defines the Kinesis storage interface.
type Storage interface {
	// Stream operations.
	CreateStream(ctx context.Context, req *CreateStreamRequest) error
	DeleteStream(ctx context.Context, streamName string) error
	DescribeStream(ctx context.Context, streamName string, limit int32, exclusiveStartShardID string) (*Stream, []*Shard, bool, error)
	ListStreams(ctx context.Context, exclusiveStartStreamName string, limit int32) ([]*Stream, bool, error)
	ListShards(ctx context.Context, streamName string, afterShardID string, maxResults int32) ([]*Shard, string, error)

	// Record operations.
	PutRecord(ctx context.Context, streamName string, data []byte, partitionKey string, explicitHashKey string) (string, string, error)
	PutRecords(ctx context.Context, streamName string, records []PutRecordsRequestEntry) ([]PutRecordsResultEntry, int32, error)
	GetShardIterator(ctx context.Context, streamName, shardID, iteratorType string, startingSeqNum string, timestamp float64) (string, error)
	GetRecords(ctx context.Context, shardIterator string, limit int32) ([]*Record, string, int64, error)

	// DispatchAction dispatches the request to the appropriate handler.
	DispatchAction(action string) bool
}

// Option is a configuration option for MemoryStorage.
type Option func(*MemoryStorage)

// WithDataDir enables persistent storage in the specified directory.
func WithDataDir(dir string) Option {
	return func(s *MemoryStorage) {
		s.dataDir = dir
	}
}

// Compile-time interface checks.
var (
	_ json.Marshaler   = (*MemoryStorage)(nil)
	_ json.Unmarshaler = (*MemoryStorage)(nil)
)

// MemoryStorage implements Storage with in-memory data.
type MemoryStorage struct {
	mu              sync.RWMutex                  `json:"-"`
	Streams         map[string]*StreamData        `json:"streams"`
	shardIterators  map[string]*shardIteratorData `json:"-"`
	region          string
	accountID       string
	SequenceCounter uint64 `json:"sequenceCounter"`
	dataDir         string
}

// StreamData holds stream information and its shards.
type StreamData struct {
	Stream *Stream               `json:"stream"`
	Shards map[string]*ShardData `json:"shards"`
}

// ShardData holds shard information and its records.
type ShardData struct {
	Shard   *Shard    `json:"shard"`
	Records []*Record `json:"records"`
}

// shardIteratorData holds shard iterator state.
type shardIteratorData struct {
	streamName string
	shardID    string
	position   int
	expiresAt  time.Time
}

// NewMemoryStorage creates a new in-memory storage.
func NewMemoryStorage(opts ...Option) *MemoryStorage {
	region := os.Getenv("AWS_DEFAULT_REGION")
	if region == "" {
		region = defaultRegion
	}

	s := &MemoryStorage{
		Streams:        make(map[string]*StreamData),
		shardIterators: make(map[string]*shardIteratorData),
		region:         region,
		accountID:      service.AccountID(),
	}
	for _, o := range opts {
		o(s)
	}

	if s.dataDir != "" {
		_ = storage.Load(s.dataDir, "kinesis", s)
	}

	return s
}

// MarshalJSON serializes the storage state to JSON.
func (s *MemoryStorage) MarshalJSON() ([]byte, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	type Alias MemoryStorage

	data, err := json.Marshal(&struct{ *Alias }{Alias: (*Alias)(s)})
	if err != nil {
		return nil, fmt.Errorf("failed to marshal: %w", err)
	}

	return data, nil
}

// UnmarshalJSON restores the storage state from JSON.
func (s *MemoryStorage) UnmarshalJSON(data []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	type Alias MemoryStorage

	aux := &struct{ *Alias }{Alias: (*Alias)(s)}

	if err := json.Unmarshal(data, aux); err != nil {
		return fmt.Errorf("failed to unmarshal: %w", err)
	}

	if s.Streams == nil {
		s.Streams = make(map[string]*StreamData)
	}

	if s.shardIterators == nil {
		s.shardIterators = make(map[string]*shardIteratorData)
	}

	return nil
}

// saveLocked persists the current state to disk while the caller holds the lock.
func (s *MemoryStorage) saveLocked() {
	if s.dataDir == "" {
		return
	}

	storage.ScheduleSave(s.dataDir, "kinesis", s.MarshalJSON)
}

// Close saves the storage state to disk if persistence is enabled.
func (s *MemoryStorage) Close() error {
	if s.dataDir == "" {
		return nil
	}

	if err := storage.Save(s.dataDir, "kinesis", s); err != nil {
		return fmt.Errorf("failed to save: %w", err)
	}

	return nil
}

// CreateStream creates a new stream.
func (s *MemoryStorage) CreateStream(_ context.Context, req *CreateStreamRequest) error {
	if !isValidStreamName(req.StreamName) {
		return &ServiceError{Code: errValidation, Message: "Invalid stream name"}
	}

	if req.ShardCount != nil && *req.ShardCount < 1 {
		return &ServiceError{Code: errValidation, Message: "Invalid shard count"}
	}

	if req.StreamModeDetails != nil && !isValidStreamMode(req.StreamModeDetails.StreamMode) {
		return &ServiceError{Code: errValidation, Message: "Invalid stream mode"}
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.Streams[req.StreamName]; exists {
		return &ServiceError{Code: errResourceInUse, Message: "Stream already exists"}
	}

	shardCount := int32(defaultShardCount)
	if req.ShardCount != nil && *req.ShardCount > 0 {
		shardCount = *req.ShardCount
	}

	s.Streams[req.StreamName] = s.newStreamData(req, shardCount)

	s.saveLocked()

	return nil
}

func (s *MemoryStorage) newStreamData(req *CreateStreamRequest, shardCount int32) *StreamData {
	now := time.Now()
	stream := &Stream{
		StreamName:              req.StreamName,
		StreamARN:               fmt.Sprintf("arn:aws:kinesis:%s:%s:stream/%s", s.region, s.accountID, req.StreamName),
		StreamStatus:            StreamStatusActive,
		ShardCount:              shardCount,
		RetentionPeriodHours:    defaultRetentionHours,
		StreamCreationTimestamp: now,
		EnhancedMonitoring:      []EnhancedMetrics{{ShardLevelMetrics: []string{}}},
		StreamModeDetails:       req.StreamModeDetails,
		OpenShardCount:          shardCount,
	}

	if stream.StreamModeDetails == nil {
		stream.StreamModeDetails = &StreamModeDetails{StreamMode: streamModeProvisioned}
	}

	return &StreamData{
		Stream: stream,
		Shards: s.createShards(shardCount),
	}
}

func (s *MemoryStorage) createShards(shardCount int32) map[string]*ShardData {
	shards := make(map[string]*ShardData)
	hashKeyRange := calculateHashKeyRanges(shardCount)

	for i := int32(0); i < shardCount; i++ {
		shardID := fmt.Sprintf("shardId-%012d", i)
		seqNum := s.nextSequenceNumber()

		shard := &Shard{
			ShardID:      shardID,
			HashKeyRange: hashKeyRange[i],
			SequenceNumberRange: SequenceNumberRange{
				StartingSequenceNumber: seqNum,
			},
		}

		shards[shardID] = &ShardData{
			Shard:   shard,
			Records: make([]*Record, 0),
		}
	}

	return shards
}

func isValidStreamName(name string) bool {
	if name == "" || len(name) > maxStreamNameLength {
		return false
	}

	for i := range name {
		c := name[i]
		if (c >= 'a' && c <= 'z') ||
			(c >= 'A' && c <= 'Z') ||
			(c >= '0' && c <= '9') ||
			c == '_' || c == '.' || c == '-' {
			continue
		}

		return false
	}

	return true
}

func isValidStreamMode(mode string) bool {
	return mode == streamModeProvisioned || mode == streamModeOnDemand
}

// DeleteStream deletes a stream.
func (s *MemoryStorage) DeleteStream(_ context.Context, streamName string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.Streams[streamName]; !exists {
		return &ServiceError{Code: errResourceNotFound, Message: msgStreamNotFound}
	}

	delete(s.Streams, streamName)

	s.saveLocked()

	return nil
}

// DescribeStream describes a stream.
func (s *MemoryStorage) DescribeStream(_ context.Context, streamName string, limit int32, exclusiveStartShardID string) (*Stream, []*Shard, bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	sd, exists := s.Streams[streamName]
	if !exists {
		return nil, nil, false, &ServiceError{Code: errResourceNotFound, Message: msgStreamNotFound}
	}

	page, more := shardsAfter(sd, exclusiveStartShardID, pageSize(limit, maxDescribeStreamShards))

	return sd.Stream, page, more, nil
}

// pageSize returns the number of items a page holds: the requested number, or
// maxSize when none or more is requested.
func pageSize(requested int32, maxSize int) int {
	if requested <= 0 {
		return maxSize
	}

	return min(int(requested), maxSize)
}

// shardsAfter returns up to size shards in ID order whose IDs sort after
// afterShardID, which need not name a shard, and whether more follow them.
func shardsAfter(sd *StreamData, afterShardID string, size int) ([]*Shard, bool) {
	shards := make([]*Shard, 0, len(sd.Shards))
	for _, shardData := range sd.Shards {
		shards = append(shards, shardData.Shard)
	}

	sort.Slice(shards, func(i, j int) bool {
		return shards[i].ShardID < shards[j].ShardID
	})

	start := sort.Search(len(shards), func(i int) bool { return shards[i].ShardID > afterShardID })
	end := min(start+size, len(shards))

	return shards[start:end], end < len(shards)
}

// ListStreams lists all streams.
func (s *MemoryStorage) ListStreams(_ context.Context, exclusiveStartStreamName string, limit int32) ([]*Stream, bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	names := make([]string, 0, len(s.Streams))
	for name := range s.Streams {
		names = append(names, name)
	}

	sort.Strings(names)

	// The first name after the start name, whose stream may be deleted by now.
	startIndex := sort.Search(len(names), func(i int) bool { return names[i] > exclusiveStartStreamName })

	endIndex := min(startIndex+pageSize(limit, maxListedStreams), len(names))

	streams := make([]*Stream, endIndex-startIndex)
	for i, name := range names[startIndex:endIndex] {
		streams[i] = s.Streams[name].Stream
	}

	return streams, endIndex < len(names), nil
}

// ListShards returns the page of shards that follows afterShardID, and the
// shard ID the next page follows, which is empty on the last page.
func (s *MemoryStorage) ListShards(_ context.Context, streamName, afterShardID string, maxResults int32) ([]*Shard, string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	sd, exists := s.Streams[streamName]
	if !exists {
		return nil, "", &ServiceError{Code: errResourceNotFound, Message: msgStreamNotFound}
	}

	page, more := shardsAfter(sd, afterShardID, pageSize(maxResults, maxListedShards))
	if !more {
		return page, "", nil
	}

	return page, page[len(page)-1].ShardID, nil
}

// PutRecord puts a single record to a stream.
func (s *MemoryStorage) PutRecord(_ context.Context, streamName string, data []byte, partitionKey, explicitHashKey string) (string, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	sd, exists := s.Streams[streamName]
	if !exists {
		return "", "", &ServiceError{Code: errResourceNotFound, Message: msgStreamNotFound}
	}

	if !isValidPartitionKey(partitionKey) {
		return "", "", &ServiceError{Code: errInvalidArgument, Message: "Invalid PartitionKey"}
	}

	hashKey := explicitHashKey
	if hashKey == "" {
		hashKey = computeHashKey(partitionKey)
	} else if !isValidExplicitHashKey(hashKey) {
		return "", "", &ServiceError{Code: errInvalidArgument, Message: "Invalid ExplicitHashKey"}
	}

	shardID := s.findShardForHashKey(sd, hashKey)
	if shardID == "" {
		return "", "", &ServiceError{Code: errInvalidArgument, Message: "Could not determine shard for partition key"}
	}

	seqNum := s.nextSequenceNumber()
	record := &Record{
		Data:                        data,
		PartitionKey:                partitionKey,
		SequenceNumber:              seqNum,
		ApproximateArrivalTimestamp: time.Now(),
	}

	sd.Shards[shardID].Records = append(sd.Shards[shardID].Records, record)

	s.saveLocked()

	return shardID, seqNum, nil
}

// PutRecords puts multiple records to a stream.
func (s *MemoryStorage) PutRecords(_ context.Context, streamName string, records []PutRecordsRequestEntry) ([]PutRecordsResultEntry, int32, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	sd, exists := s.Streams[streamName]
	if !exists {
		return nil, 0, &ServiceError{Code: errResourceNotFound, Message: msgStreamNotFound}
	}

	results := make([]PutRecordsResultEntry, len(records))

	for i, entry := range records {
		results[i] = s.putRecordsEntry(sd, entry)
	}

	var failedCount int32

	for _, r := range results {
		if r.ErrorCode != "" {
			failedCount++
		}
	}

	s.saveLocked()

	return results, failedCount, nil
}

func (s *MemoryStorage) putRecordsEntry(sd *StreamData, entry PutRecordsRequestEntry) PutRecordsResultEntry {
	if !isValidPartitionKey(entry.PartitionKey) {
		return newPutRecordsFailure("Invalid PartitionKey")
	}

	hashKey := entry.ExplicitHashKey
	if hashKey == "" {
		hashKey = computeHashKey(entry.PartitionKey)
	} else if !isValidExplicitHashKey(hashKey) {
		return newPutRecordsFailure("Invalid ExplicitHashKey")
	}

	shardID := s.findShardForHashKey(sd, hashKey)
	if shardID == "" {
		return newPutRecordsFailure("Could not determine shard for partition key")
	}

	seqNum := s.nextSequenceNumber()
	record := &Record{
		Data:                        entry.Data,
		PartitionKey:                entry.PartitionKey,
		SequenceNumber:              seqNum,
		ApproximateArrivalTimestamp: time.Now(),
	}

	sd.Shards[shardID].Records = append(sd.Shards[shardID].Records, record)

	return PutRecordsResultEntry{
		ShardID:        shardID,
		SequenceNumber: seqNum,
	}
}

func newPutRecordsFailure(message string) PutRecordsResultEntry {
	return PutRecordsResultEntry{ErrorCode: errInvalidArgument, ErrorMessage: message}
}

// GetShardIterator gets a shard iterator.
func (s *MemoryStorage) GetShardIterator(_ context.Context, streamName, shardID, iteratorType, startingSeqNum string, _ float64) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	sd, exists := s.Streams[streamName]
	if !exists {
		return "", &ServiceError{Code: errResourceNotFound, Message: msgStreamNotFound}
	}

	shardData, exists := sd.Shards[shardID]
	if !exists {
		return "", &ServiceError{Code: errResourceNotFound, Message: "Shard not found"}
	}

	var position int

	switch iteratorType {
	case string(ShardIteratorTypeTrimHorizon):
		position = 0
	case string(ShardIteratorTypeLatest):
		position = len(shardData.Records)
	case string(ShardIteratorTypeAtSequenceNumber), string(ShardIteratorTypeAfterSequenceNumber):
		after := iteratorType == string(ShardIteratorTypeAfterSequenceNumber)

		var err error
		if position, err = s.findPositionAtSequenceNumber(shardData.Records, startingSeqNum, after); err != nil {
			return "", err
		}
	default:
		return "", &ServiceError{Code: errInvalidArgument, Message: "Invalid ShardIteratorType"}
	}

	iteratorID := fmt.Sprintf("%s:%s:%d:%d", streamName, shardID, position, time.Now().UnixNano())
	encodedIterator := base64.StdEncoding.EncodeToString([]byte(iteratorID))

	s.shardIterators[encodedIterator] = &shardIteratorData{
		streamName: streamName,
		shardID:    shardID,
		position:   position,
		expiresAt:  time.Now().Add(shardIteratorExpiration),
	}

	s.saveLocked()

	return encodedIterator, nil
}

// GetRecords gets records from a shard.
func (s *MemoryStorage) GetRecords(_ context.Context, shardIterator string, limit int32) ([]*Record, string, int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	iterData, exists := s.shardIterators[shardIterator]
	if !exists {
		return nil, "", 0, &ServiceError{Code: errInvalidArgument, Message: "Invalid shard iterator"}
	}

	if time.Now().After(iterData.expiresAt) {
		delete(s.shardIterators, shardIterator)

		return nil, "", 0, &ServiceError{Code: errExpiredIterator, Message: "Shard iterator has expired"}
	}

	sd, exists := s.Streams[iterData.streamName]
	if !exists {
		return nil, "", 0, &ServiceError{Code: errResourceNotFound, Message: msgStreamNotFound}
	}

	shardData, exists := sd.Shards[iterData.shardID]
	if !exists {
		return nil, "", 0, &ServiceError{Code: errResourceNotFound, Message: "Shard not found"}
	}

	if limit <= 0 || limit > maxRecordsPerGet {
		limit = maxRecordsPerGet
	}

	startPos := iterData.position
	endPos := min(startPos+int(limit), len(shardData.Records))

	records := make([]*Record, endPos-startPos)
	copy(records, shardData.Records[startPos:endPos])

	delete(s.shardIterators, shardIterator)

	nextIteratorID := fmt.Sprintf("%s:%s:%d:%d", iterData.streamName, iterData.shardID, endPos, time.Now().UnixNano())
	nextIterator := base64.StdEncoding.EncodeToString([]byte(nextIteratorID))

	s.shardIterators[nextIterator] = &shardIteratorData{
		streamName: iterData.streamName,
		shardID:    iterData.shardID,
		position:   endPos,
		expiresAt:  time.Now().Add(shardIteratorExpiration),
	}

	s.saveLocked()

	return records, nextIterator, 0, nil
}

// DispatchAction checks if the action is valid.
func (s *MemoryStorage) DispatchAction(_ string) bool {
	return true
}

// Helper functions.

func (s *MemoryStorage) nextSequenceNumber() string {
	return formatSequenceNumber(atomic.AddUint64(&s.SequenceCounter, 1))
}

// formatSequenceNumber pads the number, so that sequence numbers compare as
// strings.
func formatSequenceNumber(seq uint64) string {
	return fmt.Sprintf("%021d", seq)
}

func (s *MemoryStorage) findShardForHashKey(sd *StreamData, hashKey string) string {
	hashKeyBig := new(big.Int)
	hashKeyBig.SetString(hashKey, 10)

	for shardID, shardData := range sd.Shards {
		startKey := new(big.Int)
		endKey := new(big.Int)

		startKey.SetString(shardData.Shard.HashKeyRange.StartingHashKey, 10)
		endKey.SetString(shardData.Shard.HashKeyRange.EndingHashKey, 10)

		if hashKeyBig.Cmp(startKey) >= 0 && hashKeyBig.Cmp(endKey) <= 0 {
			return shardID
		}
	}

	return ""
}

// findPositionAtSequenceNumber returns the position of the first record at the
// sequence number, or after it when after is set. No record needs to have the
// number: the StartingSequenceNumber of a shard comes before its first record.
// A number that kumo has not issued yet is refused.
func (s *MemoryStorage) findPositionAtSequenceNumber(records []*Record, seqNum string, after bool) (int, error) {
	seq, err := strconv.ParseUint(seqNum, 10, 64)
	if err != nil || seq > atomic.LoadUint64(&s.SequenceCounter) {
		return 0, &ServiceError{Code: errInvalidArgument, Message: "Invalid StartingSequenceNumber"}
	}

	if after {
		seq++
	}

	first := formatSequenceNumber(seq)

	return sort.Search(len(records), func(i int) bool { return records[i].SequenceNumber >= first }), nil
}

func computeHashKey(partitionKey string) string {
	hash := md5.Sum([]byte(partitionKey)) //nolint:gosec // MD5 used for partition key hashing, not security
	hashHex := hex.EncodeToString(hash[:])

	hashInt := new(big.Int)
	hashInt.SetString(hashHex, 16)

	return hashInt.String()
}

func isValidPartitionKey(partitionKey string) bool {
	return partitionKey != "" && len(partitionKey) <= 256
}

func isValidExplicitHashKey(hashKey string) bool {
	for _, r := range hashKey {
		if r < '0' || r > '9' {
			return false
		}
	}

	hashKeyBig := new(big.Int)
	if _, ok := hashKeyBig.SetString(hashKey, 10); !ok {
		return false
	}

	maxHashKey := new(big.Int)
	maxHashKey.SetString(maxHashKeyString, 10)

	return hashKeyBig.Cmp(maxHashKey) <= 0
}

func calculateHashKeyRanges(shardCount int32) []HashKeyRange {
	maxHashKey := new(big.Int)
	maxHashKey.SetString(maxHashKeyString, 10) // 2^128 - 1

	ranges := make([]HashKeyRange, shardCount)
	shardSize := new(big.Int).Div(maxHashKey, big.NewInt(int64(shardCount)))

	for i := range shardCount {
		start := new(big.Int).Mul(shardSize, big.NewInt(int64(i)))
		end := new(big.Int).Mul(shardSize, big.NewInt(int64(i+1)))
		end.Sub(end, big.NewInt(1))

		if i == shardCount-1 {
			end = maxHashKey
		}

		ranges[i] = HashKeyRange{
			StartingHashKey: start.String(),
			EndingHashKey:   end.String(),
		}
	}

	return ranges
}
