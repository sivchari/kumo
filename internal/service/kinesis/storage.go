package kinesis

import (
	"context"
	"crypto/md5" //nolint:gosec // MD5 used for partition key hashing, not security
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/big"
	"os"
	"slices"
	"sort"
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
	defaultRegion       = "us-east-1"
	onDemandShardCount  = 4
	maxStreamNameLength = 128
	maxHashKeyString    = "340282366920938463463374607431768211455"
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

// snapshotFormat is the version of what MemoryStorage persists. A snapshot
// without one was written with sequence numbers that name no shard.
const snapshotFormat = 1

// Storage defines the Kinesis storage interface.
type Storage interface {
	// Stream operations.
	CreateStream(ctx context.Context, req *CreateStreamRequest) error
	DeleteStream(ctx context.Context, streamName string) error
	Stream(ctx context.Context, streamName string) (*Stream, error)
	DescribeStream(ctx context.Context, streamName string, limit int32, exclusiveStartShardID string) (*Stream, []*Shard, bool, error)
	ListStreams(ctx context.Context, exclusiveStartStreamName string, limit int32) ([]*Stream, bool, error)
	ListShards(ctx context.Context, streamName string, afterShardID string, maxResults int32) ([]*Shard, string, error)
	ListFilteredShards(ctx context.Context, streamName, afterShardID string, maxResults int32, filter ShardFilter) ([]*Shard, string, error)

	// Resharding.
	SplitShard(ctx context.Context, streamName, shardID, newStartingHashKey string) error
	MergeShards(ctx context.Context, streamName, shardID, adjacentShardID string) error
	UpdateShardCount(ctx context.Context, streamName string, target int32) (int32, error)

	// Settings of a stream.
	IncreaseStreamRetentionPeriod(ctx context.Context, streamName string, hours int32) error
	DecreaseStreamRetentionPeriod(ctx context.Context, streamName string, hours int32) error
	AddTagsToStream(ctx context.Context, streamName string, tags map[string]string) error
	RemoveTagsFromStream(ctx context.Context, streamName string, keys []string) error
	StreamTags(ctx context.Context, streamName string) (map[string]string, error)
	StartStreamEncryption(ctx context.Context, streamName, keyID string) error
	StopStreamEncryption(ctx context.Context, streamName string) error
	UpdateStreamMode(ctx context.Context, streamName, mode string, warm *int32) error
	UpdateMaxRecordSize(ctx context.Context, streamName string, kib int32) error
	UpdateStreamWarmThroughput(ctx context.Context, streamName string, mibps int32) error
	UpdateEnhancedMonitoring(ctx context.Context, streamName string, metrics []string, enable bool) ([]string, []string, error)

	// Settings and limits of the account.
	Limits(ctx context.Context) (*DescribeLimitsResponse, error)
	AccountSettings(ctx context.Context) (*AccountSettingsResponse, error)
	UpdateAccountSettings(ctx context.Context, status string) (*AccountSettingsResponse, error)

	// Enhanced fan-out consumers.
	RegisterStreamConsumer(ctx context.Context, streamName, consumerName string, tags map[string]string) (*Consumer, error)
	StreamConsumer(ctx context.Context, ref resourceRef) (*Consumer, string, error)
	DeregisterStreamConsumer(ctx context.Context, ref resourceRef) error
	ListStreamConsumers(ctx context.Context, streamName, after string, size int) ([]*Consumer, bool, error)

	// Tags and policies of streams and consumers.
	TagResource(ctx context.Context, ref resourceRef, tags map[string]string) error
	UntagResource(ctx context.Context, ref resourceRef, keys []string) error
	ResourceTags(ctx context.Context, ref resourceRef) (map[string]string, error)
	PutResourcePolicy(ctx context.Context, ref resourceRef, policy string) error
	ResourcePolicy(ctx context.Context, ref resourceRef) (string, error)
	DeleteResourcePolicy(ctx context.Context, ref resourceRef) error

	// Record operations.
	PutRecord(ctx context.Context, streamName string, data []byte, partitionKey string, explicitHashKey string) (string, string, error)
	PutRecords(ctx context.Context, streamName string, records []PutRecordsRequestEntry) ([]PutRecordsResultEntry, int32, error)
	GetShardIterator(ctx context.Context, streamName, shardID, iteratorType string, startingSeqNum string, at float64) (string, error)
	GetRecords(ctx context.Context, shardIterator string, limit int32) ([]*Record, string, int64, error)
	ChildShards(ctx context.Context, streamName, shardID string) ([]ChildShard, error)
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
	_ Storage          = (*MemoryStorage)(nil)
	_ json.Marshaler   = (*MemoryStorage)(nil)
	_ json.Unmarshaler = (*MemoryStorage)(nil)
)

// MemoryStorage implements Storage with in-memory data.
type MemoryStorage struct {
	mu              sync.RWMutex           `json:"-"`
	Streams         map[string]*StreamData `json:"streams"`
	region          string
	accountID       string
	SequenceCounter uint64 `json:"sequenceCounter"`
	Format          int    `json:"format"`
	// LegacySequence is the last counter issued before the current sequence
	// number format, up to which consumers may hold numbers of the old one.
	LegacySequence uint64      `json:"legacySequence,omitempty"`
	Commitment     *commitment `json:"commitment,omitempty"`
	dataDir        string
}

// StreamData holds stream information and its shards.
type StreamData struct {
	Stream *Stream               `json:"stream"`
	Shards map[string]*ShardData `json:"shards"`
	Tags   map[string]string     `json:"tags,omitempty"`
	Policy string                `json:"policy,omitempty"`
	// Consumers are keyed by their name.
	Consumers map[string]*Consumer `json:"consumers,omitempty"`
}

// ShardData holds shard information and its records.
type ShardData struct {
	Shard   *Shard    `json:"shard"`
	Records []*Record `json:"records"`
}

// NewMemoryStorage creates a new in-memory storage.
func NewMemoryStorage(opts ...Option) *MemoryStorage {
	region := os.Getenv("AWS_DEFAULT_REGION")
	if region == "" {
		region = defaultRegion
	}

	s := &MemoryStorage{
		Streams:   make(map[string]*StreamData),
		region:    region,
		accountID: service.AccountID(),
		Format:    snapshotFormat,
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
	s.Format, s.LegacySequence, s.Commitment = 0, 0, nil

	if err := json.Unmarshal(data, aux); err != nil {
		return fmt.Errorf("failed to unmarshal: %w", err)
	}

	if s.Streams == nil {
		s.Streams = make(map[string]*StreamData)
	}

	if s.Format == 0 {
		s.upgradeLocked()
	}

	return nil
}

// upgradeLocked fills in what a snapshot of an earlier version leaves unset.
func (s *MemoryStorage) upgradeLocked() {
	s.Format = snapshotFormat
	s.LegacySequence = s.SequenceCounter

	for _, sd := range s.Streams {
		if sd.Stream.EncryptionType == "" {
			sd.Stream.EncryptionType = encryptionNone
		}

		if sd.Stream.MaxRecordSizeInKiB == 0 {
			sd.Stream.MaxRecordSizeInKiB = defaultMaxRecordSizeKiB
		}
	}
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

// streamLocked returns the stream of the name.
func (s *MemoryStorage) streamLocked(name string) (*StreamData, error) {
	sd, exists := s.Streams[name]
	if !exists {
		return nil, &ServiceError{Code: errResourceNotFound, Message: msgStreamNotFound}
	}

	return sd, nil
}

// shardLocked returns the shard of the stream.
func (s *MemoryStorage) shardLocked(streamName, shardID string) (*ShardData, error) {
	sd, err := s.streamLocked(streamName)
	if err != nil {
		return nil, err
	}

	data, exists := sd.Shards[shardID]
	if !exists {
		return nil, &ServiceError{Code: errResourceNotFound, Message: "Shard not found"}
	}

	return data, nil
}

// updateStream applies a change to a stream and persists it. A change that
// returns an error must leave the stream as it was.
func (s *MemoryStorage) updateStream(name string, change func(*StreamData) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	sd, err := s.streamLocked(name)
	if err != nil {
		return err
	}

	if err := change(sd); err != nil {
		return err
	}

	s.saveLocked()

	return nil
}

// CreateStream creates a new stream.
func (s *MemoryStorage) CreateStream(_ context.Context, req *CreateStreamRequest) error {
	mode, err := checkCreateStream(req)
	if err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.Streams[req.StreamName]; exists {
		return &ServiceError{Code: errResourceInUse, Message: "Stream already exists"}
	}

	s.Streams[req.StreamName] = s.newStreamData(req, mode)

	s.saveLocked()

	return nil
}

// checkCreateStream returns the capacity mode of the stream that a request
// creates. A request that names none gets the one its ShardCount implies.
func checkCreateStream(req *CreateStreamRequest) (string, error) {
	if err := checkCreateStreamRanges(req); err != nil {
		return "", err
	}

	mode := streamModeOnDemand
	if req.ShardCount != nil {
		mode = streamModeProvisioned
	}

	if req.StreamModeDetails != nil {
		mode = req.StreamModeDetails.StreamMode
	}

	var message string

	switch {
	case mode == streamModeOnDemand && req.ShardCount != nil:
		message = "ShardCount cannot be set while creating stream in On-Demand StreamMode"
	case mode == streamModeProvisioned && req.ShardCount == nil:
		message = "ShardCount cannot be null when creating stream in PROVISIONED StreamMode"
	case mode == streamModeProvisioned && req.RecordDistributionStrategy != "":
		message = "RecordDistributionStrategy can only be set for On-Demand streams"
	default:
		return mode, nil
	}

	return "", &ServiceError{Code: errInvalidArgument, Message: message}
}

// checkCreateStreamRanges refuses a member whose value is out of its range.
func checkCreateStreamRanges(req *CreateStreamRequest) error {
	var message string

	size, warm, strategy := req.MaxRecordSizeInKiB, req.WarmThroughputMiBps, req.RecordDistributionStrategy

	switch {
	case !isValidStreamName(req.StreamName):
		message = "Invalid stream name"
	case req.ShardCount != nil && *req.ShardCount < 1:
		message = "Invalid shard count"
	case req.StreamModeDetails != nil && !isValidStreamMode(req.StreamModeDetails.StreamMode):
		message = "Invalid stream mode"
	case size != nil && (*size < defaultMaxRecordSizeKiB || *size > maxMaxRecordSizeKiB):
		message = "Invalid MaxRecordSizeInKiB"
	case warm != nil && *warm < 0:
		message = msgInvalidWarm
	case strategy != "" && strategy != distributionAuto && strategy != distributionUserPartitionKey:
		message = "Invalid RecordDistributionStrategy"
	default:
		return checkTags(req.Tags, maxStreamTags)
	}

	return &ServiceError{Code: errValidation, Message: message}
}

func (s *MemoryStorage) newStreamData(req *CreateStreamRequest, mode string) *StreamData {
	shardCount := int32(onDemandShardCount)
	if req.ShardCount != nil {
		shardCount = *req.ShardCount
	}

	stream := &Stream{
		StreamName:                 req.StreamName,
		StreamARN:                  fmt.Sprintf("arn:aws:kinesis:%s:%s:stream/%s", s.region, s.accountID, req.StreamName),
		StreamStatus:               StreamStatusActive,
		ShardCount:                 shardCount,
		RetentionPeriodHours:       minRetentionHours,
		StreamCreationTimestamp:    time.Now(),
		EnhancedMonitoring:         []EnhancedMetrics{{ShardLevelMetrics: []string{}}},
		EncryptionType:             encryptionNone,
		StreamModeDetails:          &StreamModeDetails{StreamMode: mode},
		OpenShardCount:             shardCount,
		MaxRecordSizeInKiB:         defaultMaxRecordSizeKiB,
		WarmThroughputMiBps:        req.WarmThroughputMiBps,
		RecordDistributionStrategy: req.RecordDistributionStrategy,
	}

	if req.MaxRecordSizeInKiB != nil {
		stream.MaxRecordSizeInKiB = *req.MaxRecordSizeInKiB
	}

	return &StreamData{
		Stream: stream,
		Shards: s.createShards(shardCount),
		Tags:   req.Tags,
	}
}

func (s *MemoryStorage) createShards(shardCount int32) map[string]*ShardData {
	shards := make(map[string]*ShardData)

	for i, hashKeyRange := range calculateHashKeyRanges(shardCount) {
		shard := s.newShard(i, hashKeyRange)
		shards[shard.Shard.ShardID] = shard
	}

	return shards
}

// newShard returns the open shard of the index in its stream.
func (s *MemoryStorage) newShard(index int, hashKeys HashKeyRange) *ShardData {
	key := atomic.AddUint64(&s.SequenceCounter, 1)

	return &ShardData{
		Shard: &Shard{
			ShardID:      fmt.Sprintf("shardId-%012d", index),
			HashKeyRange: hashKeys,
			SequenceNumberRange: SequenceNumberRange{
				StartingSequenceNumber: formatSequenceNumber(key, key),
			},
			OpenedAt: time.Now(),
		},
		Records: make([]*Record, 0),
	}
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

	if _, err := s.streamLocked(streamName); err != nil {
		return err
	}

	delete(s.Streams, streamName)

	s.saveLocked()

	return nil
}

// Stream returns a copy of a stream.
func (s *MemoryStorage) Stream(_ context.Context, streamName string) (*Stream, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	sd, err := s.streamLocked(streamName)
	if err != nil {
		return nil, err
	}

	stream := *sd.Stream

	return &stream, nil
}

// DescribeStream describes a stream.
func (s *MemoryStorage) DescribeStream(_ context.Context, streamName string, limit int32, exclusiveStartShardID string) (*Stream, []*Shard, bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	sd, err := s.streamLocked(streamName)
	if err != nil {
		return nil, nil, false, err
	}

	stream := *sd.Stream
	page, more := shardsAfter(sd, exclusiveStartShardID, pageSize(limit, maxDescribeStreamShards))

	return &stream, page, more, nil
}

// pageSize returns the number of items a page holds: the requested number, or
// maxSize when none or more is requested.
func pageSize(requested int32, maxSize int) int {
	if requested <= 0 {
		return maxSize
	}

	return min(int(requested), maxSize)
}

// shardsAfter returns copies of up to size shards in ID order whose IDs sort
// after afterShardID, which need not name a shard, and whether more follow them.
func shardsAfter(sd *StreamData, afterShardID string, size int) ([]*Shard, bool) {
	shards := make([]*Shard, 0, len(sd.Shards))

	for _, shardData := range sd.Shards {
		shard := *shardData.Shard
		shards = append(shards, &shard)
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
		stream := *s.Streams[name].Stream
		streams[i] = &stream
	}

	return streams, endIndex < len(names), nil
}

// ListShards returns the page of shards that follows afterShardID, and the
// shard ID the next page follows, which is empty on the last page.
func (s *MemoryStorage) ListShards(_ context.Context, streamName, afterShardID string, maxResults int32) ([]*Shard, string, error) {
	return s.listShards(streamName, afterShardID, maxResults, ShardFilter{})
}

// ListFilteredShards is ListShards with the shards that the filter lists.
func (s *MemoryStorage) ListFilteredShards(_ context.Context, streamName, afterShardID string, maxResults int32, filter ShardFilter) ([]*Shard, string, error) {
	return s.listShards(streamName, afterShardID, maxResults, filter)
}

func (s *MemoryStorage) listShards(streamName, afterShardID string, maxResults int32, filter ShardFilter) ([]*Shard, string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	sd, err := s.streamLocked(streamName)
	if err != nil {
		return nil, "", err
	}

	horizon := time.Now().Add(-sd.Stream.retention())
	if created := sd.Stream.StreamCreationTimestamp; created.After(horizon) {
		horizon = created
	}

	shards, _ := shardsAfter(sd, afterShardID, len(sd.Shards))
	shards = slices.DeleteFunc(shards, func(shard *Shard) bool { return !filter.keeps(shard, horizon) })

	size := pageSize(maxResults, maxListedShards)
	if len(shards) <= size {
		return shards, "", nil
	}

	return shards[:size], shards[size-1].ShardID, nil
}

func computeHashKey(partitionKey string) string {
	hash := md5.Sum([]byte(partitionKey)) //nolint:gosec // MD5 used for partition key hashing, not security
	hashHex := hex.EncodeToString(hash[:])

	hashInt := new(big.Int)
	hashInt.SetString(hashHex, 16)

	return hashInt.String()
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
