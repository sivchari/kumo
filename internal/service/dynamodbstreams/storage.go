package dynamodbstreams

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/sivchari/kumo/internal/streams"
)

const (
	defaultMaxRecords       = 1000
	shardIteratorExpiration = 15 * time.Minute
)

// Iterator types of GetShardIterator.
const (
	iteratorTrimHorizon         = "TRIM_HORIZON"
	iteratorLatest              = "LATEST"
	iteratorAtSequenceNumber    = "AT_SEQUENCE_NUMBER"
	iteratorAfterSequenceNumber = "AFTER_SEQUENCE_NUMBER"
	iteratorAtTimestamp         = "AT_TIMESTAMP"
)

// Error codes of the service.
const (
	codeValidation       = "ValidationException"
	codeResourceNotFound = "ResourceNotFoundException"
	codeExpiredIterator  = "ExpiredIteratorException"
	codeLimitExceeded    = "LimitExceededException"

	msgResourceNotFound = "Requested resource not found"
)

// requestError is a refusal the client is answered with.
type requestError struct {
	code    string
	message string
}

func (e *requestError) Error() string {
	return e.code + ": " + e.message
}

func invalid(message string) error {
	return &requestError{code: codeValidation, message: message}
}

// Storage defines the DynamoDB Streams storage interface.
type Storage interface {
	DescribeStream(streamARN string, limit int32, exclusiveStartShardID string) (*StreamDescription, error)
	GetShardIterator(streamARN, shardID, iteratorType, sequenceNumber string) (string, error)
	GetShardIteratorAtTimestamp(streamARN, shardID string, instant time.Time) (string, error)
	GetRecords(shardIterator string, limit int32) ([]RecordOutput, *string, error)
	ListStreams(tableName, exclusiveStartStreamARN string, limit int) ([]StreamSummary, string)
}

// Option is a configuration option for MemoryStorage.
type Option func(*MemoryStorage)

// shardIterator is what a shard iterator carries. Holding nothing in the server,
// it can be read again until it expires and it outlives a restart.
type shardIterator struct {
	StreamARN string           `json:"streamArn"`
	ShardID   string           `json:"shardId"`
	From      streams.Position `json:"from"`
	ExpiresAt time.Time        `json:"expiresAt"`
}

// MemoryStorage implements Storage backed by the shared streams.Store.
type MemoryStorage struct {
	store *streams.Store
}

// NewMemoryStorage creates a new MemoryStorage.
func NewMemoryStorage(store *streams.Store, _ ...Option) *MemoryStorage {
	return &MemoryStorage{store: store}
}

// DescribeStream returns stream metadata from the shared store, with the shards
// after exclusiveStartShardID when one is named. A stream has one shard, so no
// limit the service accepts cuts the list short.
func (m *MemoryStorage) DescribeStream(streamARN string, _ int32, exclusiveStartShardID string) (*StreamDescription, error) {
	info, shards, err := m.store.DescribeStream(streamARN)
	if err != nil {
		return nil, &requestError{code: codeResourceNotFound, message: msgResourceNotFound + ": " + streamARN}
	}

	if exclusiveStartShardID != "" {
		start := slices.IndexFunc(shards, func(sh streams.ShardInfo) bool { return sh.ShardID == exclusiveStartShardID })
		if start < 0 {
			return nil, invalid("ExclusiveStartShardId is not a shard of the stream: " + exclusiveStartShardID)
		}

		shards = shards[start+1:]
	}

	outShards := make([]Shard, len(shards))
	for i, sh := range shards {
		outShards[i] = Shard{
			ShardID:       sh.ShardID,
			ParentShardID: sh.ParentShardID,
			SequenceNumberRange: SequenceNumberRange{
				StartingSequenceNumber: sh.SequenceNumberRangeStart,
			},
		}

		if sh.SequenceNumberRangeEnd != "" {
			outShards[i].SequenceNumberRange.EndingSequenceNumber = &sh.SequenceNumberRangeEnd
		}
	}

	keySchema := make([]KeySchema, len(info.KeySchema))
	for i, ks := range info.KeySchema {
		keySchema[i] = KeySchema{
			AttributeName: ks.AttributeName,
			KeyType:       ks.KeyType,
		}
	}

	return &StreamDescription{
		StreamArn:               info.StreamARN,
		StreamLabel:             info.StreamLabel,
		StreamStatus:            info.StreamStatus,
		StreamViewType:          info.StreamViewType,
		TableName:               info.TableName,
		KeySchema:               keySchema,
		Shards:                  outShards,
		CreationRequestDateTime: float64(info.CreationTime.Unix()),
	}, nil
}

// GetShardIterator creates a shard iterator for reading stream records.
func (m *MemoryStorage) GetShardIterator(streamARN, shardID, iteratorType, sequenceNumber string) (string, error) {
	// Whatever the type, the shard has to exist.
	latest, err := m.store.LatestPosition(streamARN, shardID)
	if err != nil {
		return "", &requestError{code: codeResourceNotFound, message: msgResourceNotFound}
	}

	var from streams.Position

	switch iteratorType {
	case iteratorTrimHorizon:
	case iteratorLatest:
		from = latest
	case iteratorAtSequenceNumber, iteratorAfterSequenceNumber:
		from = streams.Position{SequenceNumber: sequenceNumber, Inclusive: iteratorType == iteratorAtSequenceNumber}
	default:
		return "", invalid("Unknown ShardIteratorType: " + iteratorType)
	}

	return encodeIterator(streamARN, shardID, from)
}

// GetShardIteratorAtTimestamp creates a shard iterator that starts at the first
// record written at or after the instant, which must not be in the future.
func (m *MemoryStorage) GetShardIteratorAtTimestamp(streamARN, shardID string, instant time.Time) (string, error) {
	if instant.After(time.Now()) {
		return "", invalid("Timestamp must not be in the future")
	}

	from, err := m.store.PositionAt(streamARN, shardID, instant)
	if err != nil {
		return "", &requestError{code: codeResourceNotFound, message: msgResourceNotFound}
	}

	return encodeIterator(streamARN, shardID, from)
}

// GetRecords reads stream records from the position the shard iterator carries.
// The next iterator is nil once a closed shard has been read to its end.
func (m *MemoryStorage) GetRecords(token string, limit int32) ([]RecordOutput, *string, error) {
	iterator, err := decodeIterator(token)
	if err != nil {
		return nil, nil, err
	}

	if limit <= 0 || limit > int32(defaultMaxRecords) {
		limit = int32(defaultMaxRecords)
	}

	records, closed, err := m.store.Records(iterator.StreamARN, iterator.ShardID, iterator.From, int(limit))
	if err != nil {
		return nil, nil, &requestError{code: codeResourceNotFound, message: msgResourceNotFound}
	}

	outputs := make([]RecordOutput, len(records))
	for i, rec := range records {
		outputs[i] = convertStreamRecord(rec)
	}

	if closed {
		return outputs, nil, nil
	}

	from := iterator.From
	if len(records) > 0 {
		from = streams.Position{SequenceNumber: records[len(records)-1].SequenceNumber}
	}

	next, err := encodeIterator(iterator.StreamARN, iterator.ShardID, from)
	if err != nil {
		return nil, nil, err
	}

	return outputs, &next, nil
}

// ListStreams returns up to limit streams after exclusiveStartStreamARN in ARN
// order, of one table when tableName is given. The second result is the ARN to
// resume after, or "" when no stream is left.
func (m *MemoryStorage) ListStreams(tableName, exclusiveStartStreamARN string, limit int) ([]StreamSummary, string) {
	listed := []StreamSummary{}

	infos := m.store.ListStreams()
	for i := range infos {
		info := &infos[i]
		if (tableName != "" && info.TableName != tableName) || info.StreamARN <= exclusiveStartStreamARN {
			continue
		}

		if len(listed) == limit {
			return listed, listed[limit-1].StreamArn
		}

		listed = append(listed, StreamSummary{
			StreamArn:   info.StreamARN,
			TableName:   info.TableName,
			StreamLabel: info.StreamLabel,
		})
	}

	return listed, ""
}

// encodeIterator returns the token of an iterator that lives from now.
func encodeIterator(streamARN, shardID string, from streams.Position) (string, error) {
	encoded, err := json.Marshal(shardIterator{
		StreamARN: streamARN,
		ShardID:   shardID,
		From:      from,
		ExpiresAt: time.Now().Add(shardIteratorExpiration),
	})
	if err != nil {
		return "", fmt.Errorf("failed to encode the shard iterator: %w", err)
	}

	return base64.StdEncoding.EncodeToString(encoded), nil
}

func decodeIterator(token string) (*shardIterator, error) {
	var iterator shardIterator

	decoded, err := base64.StdEncoding.DecodeString(token)
	if err != nil || json.Unmarshal(decoded, &iterator) != nil || iterator.StreamARN == "" {
		return nil, invalid("Invalid ShardIterator")
	}

	if time.Now().After(iterator.ExpiresAt) {
		return nil, &requestError{code: codeExpiredIterator, message: "The shard iterator has expired"}
	}

	return &iterator, nil
}

// convertStreamRecord converts an internal StreamRecord to the output format.
func convertStreamRecord(rec *streams.StreamRecord) RecordOutput {
	output := RecordOutput{
		EventID:      rec.EventID,
		EventName:    string(rec.EventName),
		EventVersion: rec.EventVersion,
		EventSource:  rec.EventSource,
		AwsRegion:    rec.AwsRegion,
		Dynamodb: &StreamRecordOutput{
			ApproximateCreationDateTime: float64(rec.CreatedAt.Unix()),
			Keys:                        convertAttributes(rec.Keys),
			NewImage:                    convertAttributes(rec.NewImage),
			OldImage:                    convertAttributes(rec.OldImage),
			SequenceNumber:              rec.SequenceNumber,
			SizeBytes:                   rec.SizeBytes,
			StreamViewType:              rec.StreamViewType,
		},
	}

	if rec.UserIdentity != nil {
		output.UserIdentity = map[string]string{"PrincipalId": rec.UserIdentity.PrincipalID, "Type": rec.UserIdentity.Type}
	}

	return output
}

// convertAttributes converts streams.AttributeValue map to AttributeOutput map.
//
//nolint:gocritic // rangeValCopy: copy needed for recursive conversion.
func convertAttributes(attrs map[string]streams.AttributeValue) map[string]AttributeOutput {
	if len(attrs) == 0 {
		return nil
	}

	result := make(map[string]AttributeOutput, len(attrs))

	for k, v := range attrs {
		result[k] = convertSingleAttribute(v)
	}

	return result
}

// convertSingleAttribute converts a single streams.AttributeValue to AttributeOutput.
//
//nolint:gocritic // hugeParam: value needed for recursive conversion.
func convertSingleAttribute(av streams.AttributeValue) AttributeOutput {
	out := make(AttributeOutput)

	switch {
	case av.S != nil:
		out["S"] = *av.S
	case av.N != nil:
		out["N"] = *av.N
	case av.B != nil:
		out["B"] = av.B
	case av.SS != nil:
		out["SS"] = av.SS
	case av.NS != nil:
		out["NS"] = av.NS
	case av.BS != nil:
		out["BS"] = av.BS
	case av.M != nil:
		m := make(map[string]AttributeOutput, len(av.M))

		for k, v := range av.M {
			m[k] = convertSingleAttribute(*v)
		}

		out["M"] = m
	case av.L != nil:
		l := make([]AttributeOutput, len(av.L))

		for i, v := range av.L {
			l[i] = convertSingleAttribute(*v)
		}

		out["L"] = l
	case av.NULL != nil:
		out["NULL"] = *av.NULL
	case av.BOOL != nil:
		out["BOOL"] = *av.BOOL
	}

	return out
}
