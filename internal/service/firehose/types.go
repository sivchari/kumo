// Package firehose provides a mock implementation of Amazon Data Firehose.
package firehose

import (
	"time"

	"github.com/sivchari/kumo/internal/service"
)

// settings are the members of a structure of the API, as JSON holds them.
type settings = map[string]any

// DeliveryStreamType represents the type of delivery stream.
type DeliveryStreamType string

// Delivery stream type constants.
const (
	DeliveryStreamTypeDirectPut             DeliveryStreamType = "DirectPut"
	DeliveryStreamTypeKinesisStreamAsSource DeliveryStreamType = "KinesisStreamAsSource"
	DeliveryStreamTypeMSKAsSource           DeliveryStreamType = "MSKAsSource"
	DeliveryStreamTypeDatabaseAsSource      DeliveryStreamType = "DatabaseAsSource"
)

const statusActive = "ACTIVE"

// DeliveryStream represents a Firehose delivery stream.
//
// A destination and the source are kept as the members of their descriptions,
// including the secrets that DescribeDeliveryStream does not show.
type DeliveryStream struct {
	DeliveryStreamName   string
	DeliveryStreamARN    string
	DeliveryStreamStatus string
	DeliveryStreamType   DeliveryStreamType
	CreateTimestamp      time.Time
	LastUpdateTimestamp  time.Time
	VersionID            string
	Destinations         []settings
	Source               settings
	// Encryption is nil while the stream is not encrypted.
	Encryption *Encryption `json:",omitempty"`
}

// Encryption is the server-side encryption of a delivery stream.
type Encryption struct {
	Status  string `json:"Status"`
	KeyType string `json:"KeyType,omitempty"`
	KeyARN  string `json:"KeyARN,omitempty"`
}

// EncryptionInput is the encryption that a request asks for.
type EncryptionInput struct {
	KeyType string `json:"KeyType"`
	KeyARN  string `json:"KeyARN,omitempty"`
}

// Record represents a record to put.
type Record struct {
	Data []byte `json:"Data"`
}

// CreateDeliveryStreamInput is the input for CreateDeliveryStream.
type CreateDeliveryStreamInput struct {
	DeliveryStreamName string           `json:"DeliveryStreamName"`
	DeliveryStreamType string           `json:"DeliveryStreamType,omitempty"`
	Encryption         *EncryptionInput `json:"DeliveryStreamEncryptionConfigurationInput,omitempty"`
	Tags               []Tag            `json:"Tags,omitempty"`
	// Members are all members of the request, of which the destination and the
	// source are read.
	Members settings `json:"-"`
}

// Tag represents a tag.
type Tag struct {
	Key   string `json:"Key"`
	Value string `json:"Value,omitempty"`
}

// CreateDeliveryStreamOutput is the output for CreateDeliveryStream.
type CreateDeliveryStreamOutput struct {
	DeliveryStreamARN string `json:"DeliveryStreamARN"`
}

// DeleteDeliveryStreamInput is the input for DeleteDeliveryStream.
type DeleteDeliveryStreamInput struct {
	DeliveryStreamName string `json:"DeliveryStreamName"`
	AllowForceDelete   bool   `json:"AllowForceDelete,omitempty"`
}

// DeleteDeliveryStreamOutput is the output for DeleteDeliveryStream.
type DeleteDeliveryStreamOutput struct{}

// DescribeDeliveryStreamInput is the input for DescribeDeliveryStream.
type DescribeDeliveryStreamInput struct {
	DeliveryStreamName          string `json:"DeliveryStreamName"`
	Limit                       int32  `json:"Limit,omitempty"`
	ExclusiveStartDestinationID string `json:"ExclusiveStartDestinationId,omitempty"`
}

// DescribeDeliveryStreamOutput is the output for DescribeDeliveryStream.
type DescribeDeliveryStreamOutput struct {
	DeliveryStreamDescription DeliveryStreamDescription `json:"DeliveryStreamDescription"`
}

// DeliveryStreamDescription describes a delivery stream.
type DeliveryStreamDescription struct {
	DeliveryStreamName                    string     `json:"DeliveryStreamName"`
	DeliveryStreamARN                     string     `json:"DeliveryStreamARN"`
	DeliveryStreamStatus                  string     `json:"DeliveryStreamStatus"`
	DeliveryStreamType                    string     `json:"DeliveryStreamType"`
	CreateTimestamp                       float64    `json:"CreateTimestamp"`
	LastUpdateTimestamp                   float64    `json:"LastUpdateTimestamp,omitempty"`
	VersionID                             string     `json:"VersionId"`
	Destinations                          []settings `json:"Destinations"`
	HasMoreDestinations                   bool       `json:"HasMoreDestinations"`
	Source                                settings   `json:"Source,omitempty"`
	DeliveryStreamEncryptionConfiguration Encryption `json:"DeliveryStreamEncryptionConfiguration"`
}

// ListDeliveryStreamsInput is the input for ListDeliveryStreams.
type ListDeliveryStreamsInput struct {
	DeliveryStreamType               string `json:"DeliveryStreamType,omitempty"`
	ExclusiveStartDeliveryStreamName string `json:"ExclusiveStartDeliveryStreamName,omitempty"`
	Limit                            *int32 `json:"Limit,omitempty"`
}

// ListDeliveryStreamsOutput is the output for ListDeliveryStreams.
type ListDeliveryStreamsOutput struct {
	DeliveryStreamNames    []string `json:"DeliveryStreamNames"`
	HasMoreDeliveryStreams bool     `json:"HasMoreDeliveryStreams"`
}

// PutRecordInput is the input for PutRecord.
type PutRecordInput struct {
	DeliveryStreamName string `json:"DeliveryStreamName"`
	Record             Record `json:"Record"`
}

// PutRecordOutput is the output for PutRecord.
type PutRecordOutput struct {
	RecordID  string `json:"RecordId"`
	Encrypted bool   `json:"Encrypted"`
}

// PutRecordBatchInput is the input for PutRecordBatch.
type PutRecordBatchInput struct {
	DeliveryStreamName string   `json:"DeliveryStreamName"`
	Records            []Record `json:"Records"`
}

// PutRecordBatchOutput is the output for PutRecordBatch.
type PutRecordBatchOutput struct {
	FailedPutCount   int32                         `json:"FailedPutCount"`
	Encrypted        bool                          `json:"Encrypted"`
	RequestResponses []PutRecordBatchResponseEntry `json:"RequestResponses"`
}

// PutRecordBatchResponseEntry is a response entry for PutRecordBatch.
type PutRecordBatchResponseEntry struct {
	RecordID     string `json:"RecordId,omitempty"`
	ErrorCode    string `json:"ErrorCode,omitempty"`
	ErrorMessage string `json:"ErrorMessage,omitempty"`
}

// UpdateDestinationInput is the input for UpdateDestination.
type UpdateDestinationInput struct {
	DeliveryStreamName             string `json:"DeliveryStreamName"`
	CurrentDeliveryStreamVersionID string `json:"CurrentDeliveryStreamVersionId"`
	DestinationID                  string `json:"DestinationId"`
	// Members are all members of the request, of which the update of the
	// destination is read.
	Members settings `json:"-"`
}

// UpdateDestinationOutput is the output for UpdateDestination.
type UpdateDestinationOutput struct{}

// StartDeliveryStreamEncryptionInput is the input for StartDeliveryStreamEncryption.
type StartDeliveryStreamEncryptionInput struct {
	DeliveryStreamName string           `json:"DeliveryStreamName"`
	Encryption         *EncryptionInput `json:"DeliveryStreamEncryptionConfigurationInput,omitempty"`
}

// StopDeliveryStreamEncryptionInput is the input for StopDeliveryStreamEncryption.
type StopDeliveryStreamEncryptionInput struct {
	DeliveryStreamName string `json:"DeliveryStreamName"`
}

// EncryptionOutput is the output for the operations that change the encryption.
type EncryptionOutput struct{}

// ListTagsForDeliveryStreamInput is the input for ListTagsForDeliveryStream.
type ListTagsForDeliveryStreamInput struct {
	DeliveryStreamName   string `json:"DeliveryStreamName"`
	ExclusiveStartTagKey string `json:"ExclusiveStartTagKey,omitempty"`
	Limit                *int32 `json:"Limit,omitempty"`
}

// ListTagsForDeliveryStreamOutput is the output for ListTagsForDeliveryStream.
type ListTagsForDeliveryStreamOutput struct {
	Tags        []Tag `json:"Tags"`
	HasMoreTags bool  `json:"HasMoreTags"`
}

// TagDeliveryStreamInput is the input for TagDeliveryStream.
type TagDeliveryStreamInput struct {
	DeliveryStreamName string `json:"DeliveryStreamName"`
	Tags               []Tag  `json:"Tags"`
}

// TagDeliveryStreamOutput is the output for TagDeliveryStream.
type TagDeliveryStreamOutput struct{}

// UntagDeliveryStreamInput is the input for UntagDeliveryStream.
type UntagDeliveryStreamInput struct {
	DeliveryStreamName string   `json:"DeliveryStreamName"`
	TagKeys            []string `json:"TagKeys"`
}

// UntagDeliveryStreamOutput is the output for UntagDeliveryStream.
type UntagDeliveryStreamOutput struct{}

// transformationEvent is what a Lambda function that transforms records is
// invoked with.
type transformationEvent struct {
	InvocationID      string                 `json:"invocationId"`
	DeliveryStreamARN string                 `json:"deliveryStreamArn"`
	Region            string                 `json:"region"`
	Records           []transformationRecord `json:"records"`
}

// transformationRecord is a record of a transformationEvent. The time is in
// milliseconds since the epoch.
type transformationRecord struct {
	RecordID                    string `json:"recordId"`
	ApproximateArrivalTimestamp int64  `json:"approximateArrivalTimestamp"`
	Data                        []byte `json:"data"`
}

// transformationResponse is what such a function returns.
type transformationResponse struct {
	Records []transformedRecord `json:"records"`
}

// transformedRecord is a record of a transformationResponse.
type transformedRecord struct {
	RecordID string `json:"recordId"`
	Result   string `json:"result"`
	Data     string `json:"data"`
}

// failedRecord is a record that goes to the error output, and why.
type failedRecord struct {
	record    StoredRecord
	code      string
	message   string
	attempts  int
	lambdaARN string
}

// errorDocument is the line Firehose writes for a record that failed.
type errorDocument struct {
	AttemptsMade           int    `json:"attemptsMade"`
	ArrivalTimestamp       int64  `json:"arrivalTimestamp"`
	ErrorCode              string `json:"errorCode"`
	ErrorMessage           string `json:"errorMessage"`
	AttemptEndingTimestamp int64  `json:"attemptEndingTimestamp"`
	RawData                []byte `json:"rawData"`
	LambdaARN              string `json:"lambdaARN,omitempty"`
}

// Error represents a service error.
type Error = service.CodedError

// Error codes.
const (
	errResourceNotFound       = "ResourceNotFoundException"
	errResourceInUse          = "ResourceInUseException"
	errInvalidArgument        = "InvalidArgumentException"
	errLimitExceeded          = "LimitExceededException"
	errConcurrentModification = "ConcurrentModificationException"
	errValidation             = "ValidationException"
	errSerialization          = "SerializationException"
)
