package firehose

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/service/firehose/types"
	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/service"
	"github.com/sivchari/kumo/internal/storage"
)

// Storage defines the interface for Firehose storage operations.
type Storage interface {
	CreateDeliveryStream(ctx context.Context, input *CreateDeliveryStreamInput) (*DeliveryStream, error)
	DeleteDeliveryStream(ctx context.Context, name string, allowForceDelete bool) error
	DescribeDeliveryStream(ctx context.Context, name string, limit int32, exclusiveStartDestinationID string) (*DeliveryStream, error)
	ListDeliveryStreams(ctx context.Context, streamType, exclusiveStartName string, limit int32) ([]string, bool, error)
	PutRecord(ctx context.Context, streamName string, record Record) (string, error)
	PutRecordBatch(ctx context.Context, streamName string, records []Record) ([]PutRecordBatchResponseEntry, int32, error)
	UpdateDestination(ctx context.Context, input *UpdateDestinationInput) error
	StartDeliveryStreamEncryption(ctx context.Context, name string, input *EncryptionInput) error
	StopDeliveryStreamEncryption(ctx context.Context, name string) error
	ListTagsForDeliveryStream(ctx context.Context, name, exclusiveStartTagKey string, limit int32) ([]Tag, bool, error)
	TagDeliveryStream(ctx context.Context, name string, tags []Tag) error
	UntagDeliveryStream(ctx context.Context, name string, tagKeys []string) error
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
	mu      sync.RWMutex           `json:"-"`
	Streams map[string]*StreamData `json:"streams"`
	dataDir string
	// wake tells Run that there may be something new to do.
	wake chan struct{}
}

// StreamData holds a delivery stream and what is still to be delivered of it.
type StreamData struct {
	Stream *DeliveryStream `json:"stream"`
	// Records wait for the destination, and Backup for the S3 backup.
	Records []StoredRecord `json:"records"`
	Backup  []StoredRecord `json:"backup,omitempty"`
	// Pending are the objects made of records that are not stored yet.
	Pending []*pendingWrite   `json:"pending,omitempty"`
	Tags    map[string]string `json:"tags,omitempty"`

	busy    bool
	planned bool
	cached  *deliveryPlan
}

// StoredRecord holds a stored record.
type StoredRecord struct {
	RecordID string    `json:"recordId"`
	Data     []byte    `json:"data"`
	Received time.Time `json:"received"`
}

// pendingWrite is an object to store.
type pendingWrite struct {
	Bucket string `json:"bucket"`
	Key    string `json:"key"`
	Body   []byte `json:"body,omitempty"`
	// Since is when the first attempt failed, and Next when to try again.
	Since    time.Time `json:"since,omitzero"`
	Next     time.Time `json:"next,omitzero"`
	Attempts int       `json:"attempts,omitempty"`
}

// appendLocked buffers records for the destination and for the backup.
func (s *MemoryStorage) appendLocked(data *StreamData, records ...StoredRecord) {
	data.Records = append(data.Records, records...)

	if plan, ok := data.plan(); ok && plan.backup != nil {
		data.Backup = append(data.Backup, records...)
	}
}

// NewMemoryStorage creates a new MemoryStorage.
func NewMemoryStorage(opts ...Option) *MemoryStorage {
	s := &MemoryStorage{
		Streams: make(map[string]*StreamData),
		wake:    make(chan struct{}, 1),
	}
	for _, o := range opts {
		o(s)
	}

	if s.dataDir != "" {
		_ = storage.Load(s.dataDir, "firehose", s)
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

	for _, data := range s.Streams {
		for i, destination := range data.Stream.Destinations {
			data.Stream.Destinations[i] = restoreDestination(destination)
		}

		restoreSource(data.Stream.Source)
	}

	return nil
}

// saveLocked persists the current state to disk while the caller holds the lock.
func (s *MemoryStorage) saveLocked() {
	if s.dataDir == "" {
		return
	}

	storage.ScheduleSave(s.dataDir, "firehose", s.MarshalJSON)
}

// Close saves the storage state to disk if persistence is enabled.
func (s *MemoryStorage) Close() error {
	if s.dataDir == "" {
		return nil
	}

	if err := storage.Save(s.dataDir, "firehose", s); err != nil {
		return fmt.Errorf("failed to save: %w", err)
	}

	return nil
}

// lookupLocked returns the stream of the name while the caller holds the lock.
func (s *MemoryStorage) lookupLocked(name string) (*StreamData, error) {
	data, exists := s.Streams[name]
	if !exists {
		return nil, &Error{
			Code:    errResourceNotFound,
			Message: fmt.Sprintf("Delivery stream %s not found", name),
		}
	}

	return data, nil
}

// CreateDeliveryStream creates a new delivery stream. A stream is created with
// the destination that input carries, or with none.
func (s *MemoryStorage) CreateDeliveryStream(_ context.Context, input *CreateDeliveryStreamInput) (*DeliveryStream, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.Streams[input.DeliveryStreamName]; exists {
		return nil, &Error{
			Code:    errResourceInUse,
			Message: fmt.Sprintf("Delivery stream %s already exists", input.DeliveryStreamName),
		}
	}

	stream, err := newDeliveryStream(input)
	if err != nil {
		return nil, err
	}

	s.Streams[input.DeliveryStreamName] = &StreamData{
		Stream:  stream,
		Records: make([]StoredRecord, 0),
		Tags:    tagsToMap(input.Tags),
	}

	s.saveLocked()
	s.poke()

	return copyStream(stream), nil
}

// tagsToMap converts a slice of tags to a key-value map.
func tagsToMap(tags []Tag) map[string]string {
	if len(tags) == 0 {
		return nil
	}

	m := make(map[string]string, len(tags))
	for _, t := range tags {
		m[t.Key] = t.Value
	}

	return m
}

func newDeliveryStream(input *CreateDeliveryStreamInput) (*DeliveryStream, error) {
	now := time.Now()

	streamType, source, err := sourceOf(input, now)
	if err != nil {
		return nil, err
	}

	stream := &DeliveryStream{
		DeliveryStreamName: input.DeliveryStreamName,
		DeliveryStreamARN: fmt.Sprintf("arn:aws:firehose:us-east-1:%s:deliverystream/%s",
			service.AccountID(), input.DeliveryStreamName),
		DeliveryStreamStatus: statusActive,
		DeliveryStreamType:   streamType,
		CreateTimestamp:      now,
		LastUpdateTimestamp:  now,
		VersionID:            "1",
		Source:               source,
	}

	if input.Encryption != nil {
		if stream.Encryption, err = encryptionOf(streamType, input.Encryption); err != nil {
			return nil, err
		}
	}

	destination := settings{destinationIDMember: uuid.New().String()}

	// A caller within kumo may create a stream of a name alone.
	if input.Members != nil {
		kind, change, err := requestedDestination(input.Members, configurationSuffix)
		if err != nil {
			return nil, err
		}

		if destination, err = updatedDestination(destination, kind, change); err != nil {
			return nil, err
		}

		warnUndelivered(input.DeliveryStreamName, kind, destination)
	}

	stream.Destinations = []settings{destination}

	return stream, nil
}

// copyStream returns a copy of stream that shares nothing with it.
func copyStream(stream *DeliveryStream) *DeliveryStream {
	copied := *stream
	copied.Source = cloneSettings(stream.Source)
	copied.Destinations = make([]settings, len(stream.Destinations))

	for i, destination := range stream.Destinations {
		copied.Destinations[i] = cloneSettings(destination)
	}

	if stream.Encryption != nil {
		encryption := *stream.Encryption
		copied.Encryption = &encryption
	}

	return &copied
}

// DeleteDeliveryStream deletes a delivery stream.
func (s *MemoryStorage) DeleteDeliveryStream(_ context.Context, name string, _ bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, err := s.lookupLocked(name); err != nil {
		return err
	}

	delete(s.Streams, name)

	s.saveLocked()

	return nil
}

// DescribeDeliveryStream returns a copy of a delivery stream.
func (s *MemoryStorage) DescribeDeliveryStream(_ context.Context, name string, _ int32, _ string) (*DeliveryStream, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	data, err := s.lookupLocked(name)
	if err != nil {
		return nil, err
	}

	return copyStream(data.Stream), nil
}

// pageAfter returns the sorted names that come after start, at most limit of
// them, and reports whether more follow. start need not be among them: it may
// have been deleted since it was listed.
func pageAfter(names []string, start string, limit int32) ([]string, bool) {
	first, found := slices.BinarySearch(names, start)
	if found {
		first++
	}

	rest := names[first:]
	if len(rest) > int(limit) {
		return rest[:limit], true
	}

	return rest, false
}

// ListDeliveryStreams lists delivery streams by name.
func (s *MemoryStorage) ListDeliveryStreams(_ context.Context, streamType, exclusiveStartName string, limit int32) ([]string, bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if limit == 0 {
		limit = 10
	}

	names := make([]string, 0, len(s.Streams))

	for name, data := range s.Streams {
		if streamType == "" || string(data.Stream.DeliveryStreamType) == streamType {
			names = append(names, name)
		}
	}

	slices.Sort(names)

	page, hasMore := pageAfter(names, exclusiveStartName, limit)

	return page, hasMore, nil
}

// PutRecord puts a record to a delivery stream.
func (s *MemoryStorage) PutRecord(ctx context.Context, streamName string, record Record) (string, error) {
	responses, _, err := s.PutRecordBatch(ctx, streamName, []Record{record})
	if err != nil {
		return "", err
	}

	return responses[0].RecordID, nil
}

// PutRecordBatch puts multiple records to a delivery stream.
func (s *MemoryStorage) PutRecordBatch(_ context.Context, streamName string, records []Record) ([]PutRecordBatchResponseEntry, int32, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, err := s.lookupLocked(streamName)
	if err != nil {
		return nil, 0, err
	}

	responses := make([]PutRecordBatchResponseEntry, len(records))
	stored := make([]StoredRecord, len(records))
	now := time.Now()

	for i, record := range records {
		recordID := uuid.New().String()
		stored[i] = StoredRecord{RecordID: recordID, Data: record.Data, Received: now}
		responses[i] = PutRecordBatchResponseEntry{RecordID: recordID}
	}

	s.appendLocked(data, stored...)
	s.saveLocked()
	s.poke()

	return responses, 0, nil
}

// UpdateDestination updates a destination at the current version of its stream.
func (s *MemoryStorage) UpdateDestination(_ context.Context, input *UpdateDestinationInput) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, err := s.lookupLocked(input.DeliveryStreamName)
	if err != nil {
		return err
	}

	stream := data.Stream
	if stream.VersionID != input.CurrentDeliveryStreamVersionID {
		return &Error{
			Code: errConcurrentModification,
			Message: "Another modification has already happened. " +
				"Fetch `VersionId` again and use it to update the destination.",
		}
	}

	i := slices.IndexFunc(stream.Destinations, func(destination settings) bool {
		return destination[destinationIDMember] == input.DestinationID
	})
	if i < 0 {
		return &Error{
			Code:    errInvalidArgument,
			Message: fmt.Sprintf("Destination %s not found", input.DestinationID),
		}
	}

	kind, change, err := requestedDestination(input.Members, updateSuffix)
	if err != nil {
		return err
	}

	destination, err := updatedDestination(stream.Destinations[i], kind, change)
	if err != nil {
		return err
	}

	version, err := strconv.Atoi(stream.VersionID)
	if err != nil {
		return fmt.Errorf("version of delivery stream %s: %w", input.DeliveryStreamName, err)
	}

	stream.Destinations[i] = destination
	stream.VersionID = strconv.Itoa(version + 1)
	stream.LastUpdateTimestamp = time.Now()
	data.planned = false

	warnUndelivered(input.DeliveryStreamName, kind, destination)
	s.saveLocked()
	s.poke()

	return nil
}

// encryptionOf returns the encryption that input asks for, which only a stream
// without a source takes. Without input the key is owned by AWS.
func encryptionOf(streamType DeliveryStreamType, input *EncryptionInput) (*Encryption, error) {
	const (
		awsOwned = string(types.KeyTypeAwsOwnedCmk)
		customer = string(types.KeyTypeCustomerManagedCmk)
	)

	encryption := &Encryption{Status: string(types.DeliveryStreamEncryptionStatusEnabled), KeyType: awsOwned}
	if input != nil {
		encryption.KeyType, encryption.KeyARN = input.KeyType, input.KeyARN
	}

	var refusal string

	switch {
	case streamType != DeliveryStreamTypeDirectPut:
		refusal = "Server-side encryption can be enabled only for a DirectPut delivery stream"
	case encryption.KeyType == customer && encryption.KeyARN == "":
		refusal = "KeyARN has to be specified when KeyType is " + customer
	case encryption.KeyType == awsOwned && encryption.KeyARN != "":
		refusal = "KeyARN cannot be specified when KeyType is " + awsOwned
	default:
		return encryption, nil
	}

	return nil, &Error{Code: errInvalidArgument, Message: refusal}
}

// StartDeliveryStreamEncryption encrypts a delivery stream, or changes its key.
func (s *MemoryStorage) StartDeliveryStreamEncryption(_ context.Context, name string, input *EncryptionInput) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, err := s.lookupLocked(name)
	if err != nil {
		return err
	}

	encryption, err := encryptionOf(data.Stream.DeliveryStreamType, input)
	if err != nil {
		return err
	}

	data.Stream.Encryption = encryption

	s.saveLocked()

	return nil
}

// StopDeliveryStreamEncryption ends the encryption of a delivery stream.
func (s *MemoryStorage) StopDeliveryStreamEncryption(_ context.Context, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, err := s.lookupLocked(name)
	if err != nil {
		return err
	}

	data.Stream.Encryption = nil

	s.saveLocked()

	return nil
}

// ListTagsForDeliveryStream returns one page of a delivery stream's tags, sorted
// by key, and reports whether further tags remain beyond the page. A limit of 0
// selects the largest. AWS documents no ordering, so keys are sorted to keep
// paging deterministic across calls.
func (s *MemoryStorage) ListTagsForDeliveryStream(_ context.Context, name, exclusiveStartTagKey string, limit int32) ([]Tag, bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	data, err := s.lookupLocked(name)
	if err != nil {
		return nil, false, err
	}

	if limit == 0 {
		limit = maxTags
	}

	keys, hasMore := pageAfter(slices.Sorted(maps.Keys(data.Tags)), exclusiveStartTagKey, limit)

	tags := make([]Tag, 0, len(keys))
	for _, k := range keys {
		tags = append(tags, Tag{Key: k, Value: data.Tags[k]})
	}

	return tags, hasMore, nil
}

// TagDeliveryStream adds or overwrites tags on a delivery stream by key.
func (s *MemoryStorage) TagDeliveryStream(_ context.Context, name string, tags []Tag) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, err := s.lookupLocked(name)
	if err != nil {
		return err
	}

	tagged := make(map[string]string, len(data.Tags)+len(tags))
	maps.Copy(tagged, data.Tags)
	maps.Copy(tagged, tagsToMap(tags))

	if len(tagged) > maxTags {
		return &Error{
			Code:    errLimitExceeded,
			Message: fmt.Sprintf("A delivery stream can have at most %d tags", maxTags),
		}
	}

	data.Tags = tagged

	s.saveLocked()

	return nil
}

// UntagDeliveryStream removes tags from a delivery stream by key.
func (s *MemoryStorage) UntagDeliveryStream(_ context.Context, name string, tagKeys []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, err := s.lookupLocked(name)
	if err != nil {
		return err
	}

	for _, k := range tagKeys {
		delete(data.Tags, k)
	}

	s.saveLocked()

	return nil
}
