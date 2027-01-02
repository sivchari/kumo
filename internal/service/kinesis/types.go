package kinesis

import (
	"time"

	"github.com/sivchari/kumo/internal/service"
)

// StreamStatus represents the status of a Kinesis stream.
type StreamStatus string

// StreamStatusActive is the status of a stream that can be used.
const StreamStatusActive StreamStatus = "ACTIVE"

// ShardIteratorType represents the type of shard iterator.
type ShardIteratorType string

// Shard iterator type constants.
const (
	ShardIteratorTypeAtSequenceNumber    ShardIteratorType = "AT_SEQUENCE_NUMBER"
	ShardIteratorTypeAfterSequenceNumber ShardIteratorType = "AFTER_SEQUENCE_NUMBER"
	ShardIteratorTypeTrimHorizon         ShardIteratorType = "TRIM_HORIZON"
	ShardIteratorTypeLatest              ShardIteratorType = "LATEST"
	ShardIteratorTypeAtTimestamp         ShardIteratorType = "AT_TIMESTAMP"
)

// Stream represents a Kinesis stream.
type Stream struct {
	StreamName                 string
	StreamARN                  string
	StreamStatus               StreamStatus
	ShardCount                 int32
	RetentionPeriodHours       int32
	StreamCreationTimestamp    time.Time
	EnhancedMonitoring         []EnhancedMetrics
	EncryptionType             string
	KeyID                      string
	StreamModeDetails          *StreamModeDetails
	OpenShardCount             int32
	ConsumerCount              int32
	MaxRecordSizeInKiB         int32
	WarmThroughputMiBps        *int32
	RecordDistributionStrategy string
}

// StreamModeDetails contains details about the stream mode.
type StreamModeDetails struct {
	StreamMode string `json:"StreamMode"`
}

// EnhancedMetrics represents enhanced monitoring metrics.
type EnhancedMetrics struct {
	ShardLevelMetrics []string `json:"ShardLevelMetrics"`
}

// Shard represents a Kinesis shard.
type Shard struct {
	ShardID               string
	ParentShardID         string
	AdjacentParentShardID string
	HashKeyRange          HashKeyRange
	SequenceNumberRange   SequenceNumberRange
	// OpenedAt and ClosedAt are when the shard took its first record and,
	// for a shard that was split or merged, stopped taking them. A snapshot
	// of an earlier version has neither.
	OpenedAt time.Time
	ClosedAt time.Time
}

// HashKeyRange represents the range of hash keys for a shard.
type HashKeyRange struct {
	StartingHashKey string `json:"StartingHashKey"`
	EndingHashKey   string `json:"EndingHashKey"`
}

// SequenceNumberRange represents the range of sequence numbers for a shard.
type SequenceNumberRange struct {
	StartingSequenceNumber string  `json:"StartingSequenceNumber"`
	EndingSequenceNumber   *string `json:"EndingSequenceNumber,omitempty"`
}

// Record represents a Kinesis record.
type Record struct {
	Data                        []byte
	PartitionKey                string
	SequenceNumber              string
	ApproximateArrivalTimestamp time.Time
	EncryptionType              string
}

// Consumer is an enhanced fan-out consumer of a stream.
type Consumer struct {
	Name      string
	ARN       string
	CreatedAt time.Time
	Tags      map[string]string
	Policy    string
}

// ConsumerOutput is the output representation of a consumer.
type ConsumerOutput struct {
	ConsumerName              string    `json:"ConsumerName"`
	ConsumerARN               string    `json:"ConsumerARN"`
	ConsumerStatus            string    `json:"ConsumerStatus"`
	ConsumerCreationTimestamp timestamp `json:"ConsumerCreationTimestamp"`
}

// ConsumerDescription is a consumer with its stream.
type ConsumerDescription struct {
	ConsumerOutput

	StreamARN string `json:"StreamARN"`
}

// RegisterStreamConsumerRequest is the request for RegisterStreamConsumer.
type RegisterStreamConsumerRequest struct {
	StreamARN    string            `json:"StreamARN"`
	ConsumerName string            `json:"ConsumerName"`
	Tags         map[string]string `json:"Tags,omitempty"`
}

// RegisterStreamConsumerResponse is the response for RegisterStreamConsumer.
type RegisterStreamConsumerResponse struct {
	Consumer ConsumerOutput `json:"Consumer"`
}

// StreamConsumerRequest is the request for DescribeStreamConsumer and
// DeregisterStreamConsumer.
type StreamConsumerRequest struct {
	StreamARN    string `json:"StreamARN,omitempty"`
	ConsumerName string `json:"ConsumerName,omitempty"`
	ConsumerARN  string `json:"ConsumerARN,omitempty"`
}

// DescribeStreamConsumerResponse is the response for DescribeStreamConsumer.
type DescribeStreamConsumerResponse struct {
	ConsumerDescription ConsumerDescription `json:"ConsumerDescription"`
}

// ListStreamConsumersRequest is the request for ListStreamConsumers.
type ListStreamConsumersRequest struct {
	StreamARN               string     `json:"StreamARN"`
	MaxResults              *int32     `json:"MaxResults,omitempty"`
	NextToken               string     `json:"NextToken,omitempty"`
	StreamCreationTimestamp *timestamp `json:"StreamCreationTimestamp,omitempty"`
}

// ListStreamConsumersResponse is the response for ListStreamConsumers.
type ListStreamConsumersResponse struct {
	Consumers []ConsumerOutput `json:"Consumers"`
	NextToken string           `json:"NextToken,omitempty"`
}

// PutResourcePolicyRequest is the request for PutResourcePolicy.
type PutResourcePolicyRequest struct {
	ResourceARN string `json:"ResourceARN"`
	Policy      string `json:"Policy"`
}

// ResourcePolicyRequest is the request for GetResourcePolicy and
// DeleteResourcePolicy.
type ResourcePolicyRequest struct {
	ResourceARN string `json:"ResourceARN"`
}

// GetResourcePolicyResponse is the response for GetResourcePolicy.
type GetResourcePolicyResponse struct {
	Policy string `json:"Policy"`
}

// StartingPosition is where a subscription reads from.
type StartingPosition struct {
	Type           string     `json:"Type"`
	SequenceNumber string     `json:"SequenceNumber,omitempty"`
	Timestamp      *timestamp `json:"Timestamp,omitempty"`
}

// SubscribeToShardRequest is the request for SubscribeToShard.
type SubscribeToShardRequest struct {
	ConsumerARN      string            `json:"ConsumerARN"`
	ShardID          string            `json:"ShardId"`
	StartingPosition *StartingPosition `json:"StartingPosition"`
}

// SubscribeToShardEvent is an event of a subscription.
type SubscribeToShardEvent struct {
	Records []RecordOutput `json:"Records"`
	// ContinuationSequenceNumber is absent only at the end of a shard.
	ContinuationSequenceNumber string       `json:"ContinuationSequenceNumber,omitempty"`
	MillisBehindLatest         int64        `json:"MillisBehindLatest"`
	ChildShards                []ChildShard `json:"ChildShards,omitempty"`
}

// EmptyResponse is the response of an operation that returns nothing.
type EmptyResponse struct{}

// CreateStreamRequest is the request for CreateStream.
type CreateStreamRequest struct {
	StreamName                 string             `json:"StreamName"`
	ShardCount                 *int32             `json:"ShardCount,omitempty"`
	StreamModeDetails          *StreamModeDetails `json:"StreamModeDetails,omitempty"`
	Tags                       map[string]string  `json:"Tags,omitempty"`
	MaxRecordSizeInKiB         *int32             `json:"MaxRecordSizeInKiB,omitempty"`
	WarmThroughputMiBps        *int32             `json:"WarmThroughputMiBps,omitempty"`
	RecordDistributionStrategy string             `json:"RecordDistributionStrategy,omitempty"`
}

// DeleteStreamRequest is the request for DeleteStream.
type DeleteStreamRequest struct {
	StreamName              string `json:"StreamName"`
	StreamARN               string `json:"StreamARN,omitempty"`
	EnforceConsumerDeletion bool   `json:"EnforceConsumerDeletion,omitempty"`
}

// DescribeStreamRequest is the request for DescribeStream.
type DescribeStreamRequest struct {
	StreamName            string `json:"StreamName,omitempty"`
	StreamARN             string `json:"StreamARN,omitempty"`
	Limit                 *int32 `json:"Limit,omitempty"`
	ExclusiveStartShardID string `json:"ExclusiveStartShardId,omitempty"`
}

// DescribeStreamResponse is the response for DescribeStream.
type DescribeStreamResponse struct {
	StreamDescription StreamDescription `json:"StreamDescription"`
}

// DescribeStreamSummaryRequest is the request for DescribeStreamSummary.
type DescribeStreamSummaryRequest struct {
	StreamName string `json:"StreamName,omitempty"`
	StreamARN  string `json:"StreamARN,omitempty"`
}

// DescribeStreamSummaryResponse is the response for DescribeStreamSummary.
type DescribeStreamSummaryResponse struct {
	StreamDescriptionSummary StreamDescriptionSummary `json:"StreamDescriptionSummary"`
}

// StreamDescriptionSummary is the summary description of a stream.
type StreamDescriptionSummary struct {
	StreamName                 string             `json:"StreamName"`
	StreamARN                  string             `json:"StreamARN"`
	StreamStatus               string             `json:"StreamStatus"`
	StreamModeDetails          *StreamModeDetails `json:"StreamModeDetails,omitempty"`
	RetentionPeriodHours       int32              `json:"RetentionPeriodHours"`
	StreamCreationTimestamp    timestamp          `json:"StreamCreationTimestamp"`
	EnhancedMonitoring         []EnhancedMetrics  `json:"EnhancedMonitoring"`
	EncryptionType             string             `json:"EncryptionType,omitempty"`
	KeyID                      string             `json:"KeyId,omitempty"`
	OpenShardCount             int32              `json:"OpenShardCount"`
	ConsumerCount              int32              `json:"ConsumerCount"`
	MaxRecordSizeInKiB         int32              `json:"MaxRecordSizeInKiB"`
	WarmThroughput             *WarmThroughput    `json:"WarmThroughput,omitempty"`
	RecordDistributionStrategy string             `json:"RecordDistributionStrategy,omitempty"`
}

// WarmThroughput is the throughput a stream can take at once.
type WarmThroughput struct {
	TargetMiBps  int32 `json:"TargetMiBps"`
	CurrentMiBps int32 `json:"CurrentMiBps"`
}

// StreamDescription contains stream details.
type StreamDescription struct {
	StreamName              string             `json:"StreamName"`
	StreamARN               string             `json:"StreamARN"`
	StreamStatus            string             `json:"StreamStatus"`
	StreamModeDetails       *StreamModeDetails `json:"StreamModeDetails,omitempty"`
	Shards                  []ShardOutput      `json:"Shards"`
	HasMoreShards           bool               `json:"HasMoreShards"`
	RetentionPeriodHours    int32              `json:"RetentionPeriodHours"`
	StreamCreationTimestamp timestamp          `json:"StreamCreationTimestamp"`
	EnhancedMonitoring      []EnhancedMetrics  `json:"EnhancedMonitoring"`
	EncryptionType          string             `json:"EncryptionType,omitempty"`
	KeyID                   string             `json:"KeyId,omitempty"`
	OpenShardCount          int32              `json:"OpenShardCount,omitempty"`
	ConsumerCount           int32              `json:"ConsumerCount,omitempty"`
}

// ShardOutput is the output representation of a shard.
type ShardOutput struct {
	ShardID               string              `json:"ShardId"`
	ParentShardID         string              `json:"ParentShardId,omitempty"`
	AdjacentParentShardID string              `json:"AdjacentParentShardId,omitempty"`
	HashKeyRange          HashKeyRange        `json:"HashKeyRange"`
	SequenceNumberRange   SequenceNumberRange `json:"SequenceNumberRange"`
}

// ListStreamsRequest is the request for ListStreams.
type ListStreamsRequest struct {
	ExclusiveStartStreamName string `json:"ExclusiveStartStreamName,omitempty"`
	Limit                    *int32 `json:"Limit,omitempty"`
	NextToken                string `json:"NextToken,omitempty"`
}

// ListStreamsResponse is the response for ListStreams.
type ListStreamsResponse struct {
	StreamNames     []string        `json:"StreamNames"`
	HasMoreStreams  bool            `json:"HasMoreStreams"`
	NextToken       string          `json:"NextToken,omitempty"`
	StreamSummaries []StreamSummary `json:"StreamSummaries,omitempty"`
}

// StreamSummary contains a summary of a stream.
type StreamSummary struct {
	StreamName              string             `json:"StreamName"`
	StreamARN               string             `json:"StreamARN"`
	StreamStatus            string             `json:"StreamStatus"`
	StreamModeDetails       *StreamModeDetails `json:"StreamModeDetails,omitempty"`
	StreamCreationTimestamp timestamp          `json:"StreamCreationTimestamp"`
}

// ListShardsRequest is the request for ListShards.
type ListShardsRequest struct {
	StreamName              string       `json:"StreamName,omitempty"`
	StreamARN               string       `json:"StreamARN,omitempty"`
	NextToken               string       `json:"NextToken,omitempty"`
	ExclusiveStartShardID   string       `json:"ExclusiveStartShardId,omitempty"`
	MaxResults              *int32       `json:"MaxResults,omitempty"`
	StreamCreationTimestamp *timestamp   `json:"StreamCreationTimestamp,omitempty"`
	ShardFilter             *ShardFilter `json:"ShardFilter,omitempty"`
}

// ShardFilter contains filtering options for listing shards.
type ShardFilter struct {
	Type      string     `json:"Type"`
	ShardID   string     `json:"ShardId,omitempty"`
	Timestamp *timestamp `json:"Timestamp,omitempty"`
}

// ListShardsResponse is the response for ListShards.
type ListShardsResponse struct {
	Shards    []ShardOutput `json:"Shards"`
	NextToken string        `json:"NextToken,omitempty"`
}

// PutRecordRequest is the request for PutRecord.
type PutRecordRequest struct {
	StreamName                string `json:"StreamName,omitempty"`
	StreamARN                 string `json:"StreamARN,omitempty"`
	Data                      []byte `json:"Data"`
	PartitionKey              string `json:"PartitionKey"`
	ExplicitHashKey           string `json:"ExplicitHashKey,omitempty"`
	SequenceNumberForOrdering string `json:"SequenceNumberForOrdering,omitempty"`
}

// PutRecordResponse is the response for PutRecord.
type PutRecordResponse struct {
	ShardID        string `json:"ShardId"`
	SequenceNumber string `json:"SequenceNumber"`
	EncryptionType string `json:"EncryptionType,omitempty"`
}

// PutRecordsRequest is the request for PutRecords.
type PutRecordsRequest struct {
	StreamName string                   `json:"StreamName,omitempty"`
	StreamARN  string                   `json:"StreamARN,omitempty"`
	Records    []PutRecordsRequestEntry `json:"Records"`
}

// PutRecordsRequestEntry is a single record in PutRecords request.
type PutRecordsRequestEntry struct {
	Data            []byte `json:"Data"`
	PartitionKey    string `json:"PartitionKey"`
	ExplicitHashKey string `json:"ExplicitHashKey,omitempty"`
}

// PutRecordsResponse is the response for PutRecords.
type PutRecordsResponse struct {
	FailedRecordCount int32                   `json:"FailedRecordCount"`
	Records           []PutRecordsResultEntry `json:"Records"`
	EncryptionType    string                  `json:"EncryptionType,omitempty"`
}

// PutRecordsResultEntry is a single record result in PutRecords response.
type PutRecordsResultEntry struct {
	ShardID        string `json:"ShardId,omitempty"`
	SequenceNumber string `json:"SequenceNumber,omitempty"`
	ErrorCode      string `json:"ErrorCode,omitempty"`
	ErrorMessage   string `json:"ErrorMessage,omitempty"`
}

// GetShardIteratorRequest is the request for GetShardIterator.
type GetShardIteratorRequest struct {
	StreamName             string     `json:"StreamName,omitempty"`
	StreamARN              string     `json:"StreamARN,omitempty"`
	ShardID                string     `json:"ShardId"`
	ShardIteratorType      string     `json:"ShardIteratorType"`
	StartingSequenceNumber string     `json:"StartingSequenceNumber,omitempty"`
	Timestamp              *timestamp `json:"Timestamp,omitempty"`
}

// GetShardIteratorResponse is the response for GetShardIterator.
type GetShardIteratorResponse struct {
	ShardIterator string `json:"ShardIterator"`
}

// GetRecordsRequest is the request for GetRecords.
type GetRecordsRequest struct {
	ShardIterator string `json:"ShardIterator"`
	Limit         *int32 `json:"Limit,omitempty"`
	StreamARN     string `json:"StreamARN,omitempty"`
}

// GetRecordsResponse is the response for GetRecords.
type GetRecordsResponse struct {
	Records            []RecordOutput `json:"Records"`
	NextShardIterator  string         `json:"NextShardIterator,omitempty"`
	MillisBehindLatest int64          `json:"MillisBehindLatest"`
	ChildShards        []ChildShard   `json:"ChildShards,omitempty"`
}

// RecordOutput is the output representation of a record.
type RecordOutput struct {
	Data                        []byte    `json:"Data"`
	PartitionKey                string    `json:"PartitionKey"`
	SequenceNumber              string    `json:"SequenceNumber"`
	ApproximateArrivalTimestamp timestamp `json:"ApproximateArrivalTimestamp"`
	EncryptionType              string    `json:"EncryptionType,omitempty"`
}

// SplitShardRequest is the request for SplitShard.
type SplitShardRequest struct {
	StreamName         string `json:"StreamName,omitempty"`
	StreamARN          string `json:"StreamARN,omitempty"`
	ShardToSplit       string `json:"ShardToSplit"`
	NewStartingHashKey string `json:"NewStartingHashKey"`
}

// MergeShardsRequest is the request for MergeShards.
type MergeShardsRequest struct {
	StreamName           string `json:"StreamName,omitempty"`
	StreamARN            string `json:"StreamARN,omitempty"`
	ShardToMerge         string `json:"ShardToMerge"`
	AdjacentShardToMerge string `json:"AdjacentShardToMerge"`
}

// UpdateShardCountRequest is the request for UpdateShardCount.
type UpdateShardCountRequest struct {
	StreamName       string `json:"StreamName,omitempty"`
	StreamARN        string `json:"StreamARN,omitempty"`
	TargetShardCount int32  `json:"TargetShardCount"`
	ScalingType      string `json:"ScalingType"`
}

// UpdateShardCountResponse is the response for UpdateShardCount.
type UpdateShardCountResponse struct {
	StreamName        string `json:"StreamName"`
	StreamARN         string `json:"StreamARN"`
	CurrentShardCount int32  `json:"CurrentShardCount"`
	TargetShardCount  int32  `json:"TargetShardCount"`
}

// ChildShard is a shard that a closed one was split or merged into.
type ChildShard struct {
	ShardID      string       `json:"ShardId"`
	ParentShards []string     `json:"ParentShards"`
	HashKeyRange HashKeyRange `json:"HashKeyRange"`
}

// EmptyRequest is the request of an operation that takes nothing.
type EmptyRequest struct{}

// UpdateStreamModeRequest is the request for UpdateStreamMode.
type UpdateStreamModeRequest struct {
	StreamARN           string             `json:"StreamARN"`
	StreamModeDetails   *StreamModeDetails `json:"StreamModeDetails"`
	WarmThroughputMiBps *int32             `json:"WarmThroughputMiBps,omitempty"`
}

// UpdateMaxRecordSizeRequest is the request for UpdateMaxRecordSize.
type UpdateMaxRecordSizeRequest struct {
	StreamARN          string `json:"StreamARN"`
	MaxRecordSizeInKiB int32  `json:"MaxRecordSizeInKiB"`
}

// UpdateStreamWarmThroughputRequest is the request for
// UpdateStreamWarmThroughput.
type UpdateStreamWarmThroughputRequest struct {
	StreamName          string `json:"StreamName,omitempty"`
	StreamARN           string `json:"StreamARN,omitempty"`
	WarmThroughputMiBps *int32 `json:"WarmThroughputMiBps"`
}

// UpdateStreamWarmThroughputResponse is the response for
// UpdateStreamWarmThroughput.
type UpdateStreamWarmThroughputResponse struct {
	StreamName     string         `json:"StreamName"`
	StreamARN      string         `json:"StreamARN"`
	WarmThroughput WarmThroughput `json:"WarmThroughput"`
}

// DescribeLimitsResponse is the response for DescribeLimits.
type DescribeLimitsResponse struct {
	ShardLimit               int32 `json:"ShardLimit"`
	OpenShardCount           int32 `json:"OpenShardCount"`
	OnDemandStreamCount      int32 `json:"OnDemandStreamCount"`
	OnDemandStreamCountLimit int32 `json:"OnDemandStreamCountLimit"`
}

// ThroughputCommitment is a minimum throughput billing commitment.
type ThroughputCommitment struct {
	Status               string    `json:"Status"`
	StartedAt            timestamp `json:"StartedAt,omitempty"`
	EndedAt              timestamp `json:"EndedAt,omitempty"`
	EarliestAllowedEndAt timestamp `json:"EarliestAllowedEndAt,omitempty"`
}

// AccountSettingsResponse is the response for DescribeAccountSettings and
// UpdateAccountSettings.
type AccountSettingsResponse struct {
	MinimumThroughputBillingCommitment ThroughputCommitment `json:"MinimumThroughputBillingCommitment"`
}

// UpdateAccountSettingsRequest is the request for UpdateAccountSettings.
type UpdateAccountSettingsRequest struct {
	MinimumThroughputBillingCommitment *ThroughputCommitment `json:"MinimumThroughputBillingCommitment"`
}

// EnhancedMonitoringRequest is the request for EnableEnhancedMonitoring and
// DisableEnhancedMonitoring.
type EnhancedMonitoringRequest struct {
	StreamName        string   `json:"StreamName,omitempty"`
	StreamARN         string   `json:"StreamARN,omitempty"`
	ShardLevelMetrics []string `json:"ShardLevelMetrics"`
}

// EnhancedMonitoringResponse is the response for EnableEnhancedMonitoring and
// DisableEnhancedMonitoring.
type EnhancedMonitoringResponse struct {
	StreamName               string   `json:"StreamName"`
	StreamARN                string   `json:"StreamARN"`
	CurrentShardLevelMetrics []string `json:"CurrentShardLevelMetrics"`
	DesiredShardLevelMetrics []string `json:"DesiredShardLevelMetrics"`
}

// StreamRetentionPeriodRequest is the request for
// IncreaseStreamRetentionPeriod and DecreaseStreamRetentionPeriod.
type StreamRetentionPeriodRequest struct {
	StreamName           string `json:"StreamName,omitempty"`
	StreamARN            string `json:"StreamARN,omitempty"`
	RetentionPeriodHours int32  `json:"RetentionPeriodHours"`
}

// StreamEncryptionRequest is the request for StartStreamEncryption and
// StopStreamEncryption.
type StreamEncryptionRequest struct {
	StreamName     string `json:"StreamName,omitempty"`
	StreamARN      string `json:"StreamARN,omitempty"`
	EncryptionType string `json:"EncryptionType"`
	KeyID          string `json:"KeyId"`
}

// Tag is a tag of a stream.
type Tag struct {
	Key   string `json:"Key"`
	Value string `json:"Value"`
}

// AddTagsToStreamRequest is the request for AddTagsToStream.
type AddTagsToStreamRequest struct {
	StreamName string            `json:"StreamName,omitempty"`
	StreamARN  string            `json:"StreamARN,omitempty"`
	Tags       map[string]string `json:"Tags"`
}

// RemoveTagsFromStreamRequest is the request for RemoveTagsFromStream.
type RemoveTagsFromStreamRequest struct {
	StreamName string   `json:"StreamName,omitempty"`
	StreamARN  string   `json:"StreamARN,omitempty"`
	TagKeys    []string `json:"TagKeys"`
}

// ListTagsForStreamRequest is the request for ListTagsForStream.
type ListTagsForStreamRequest struct {
	StreamName           string `json:"StreamName,omitempty"`
	StreamARN            string `json:"StreamARN,omitempty"`
	ExclusiveStartTagKey string `json:"ExclusiveStartTagKey,omitempty"`
	Limit                *int32 `json:"Limit,omitempty"`
}

// ListTagsForStreamResponse is the response for ListTagsForStream.
type ListTagsForStreamResponse struct {
	Tags        []Tag `json:"Tags"`
	HasMoreTags bool  `json:"HasMoreTags"`
}

// TagResourceRequest is the request for TagResource.
type TagResourceRequest struct {
	ResourceARN string            `json:"ResourceARN"`
	Tags        map[string]string `json:"Tags"`
}

// UntagResourceRequest is the request for UntagResource.
type UntagResourceRequest struct {
	ResourceARN string   `json:"ResourceARN"`
	TagKeys     []string `json:"TagKeys"`
}

// ListTagsForResourceRequest is the request for ListTagsForResource.
type ListTagsForResourceRequest struct {
	ResourceARN string `json:"ResourceARN"`
}

// ListTagsForResourceResponse is the response for ListTagsForResource.
type ListTagsForResourceResponse struct {
	Tags []Tag `json:"Tags"`
}

// ErrorResponse represents an error response.
type ErrorResponse struct {
	Type    string `json:"__type"`
	Message string `json:"message"`
}

// ServiceError represents a service-level error.
type ServiceError = service.CodedError
