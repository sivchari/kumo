// Package sqs provides SQS service emulation for kumo.
package sqs

import (
	"bytes"
	"maps"
	"time"
)

// Queue represents an SQS queue.
type Queue struct {
	Name                      string
	URL                       string
	ARN                       string
	Tags                      map[string]string
	CreatedTimestamp          time.Time
	LastModifiedTimestamp     time.Time
	VisibilityTimeout         int
	MessageRetentionPeriod    int
	DelaySeconds              int
	MaxMessageSize            int
	ReceiveWaitTimeSeconds    int
	FifoQueue                 bool
	ContentBasedDeduplication bool
	Policy                    string // JSON string: IAM policy document
	RedrivePolicy             string // JSON string: {"deadLetterTargetArn":"...","maxReceiveCount":"N"}
	MaxReceiveCount           int    // Parsed from RedrivePolicy
	DeadLetterTargetArn       string // Parsed from RedrivePolicy
	RedriveAllowPolicy        string // JSON string: {"redrivePermission":"..."}

	// KmsMasterKeyID is the SSE-KMS key the queue is encrypted with. Empty means
	// the queue is not on SSE-KMS.
	KmsMasterKeyID string
	// KmsDataKeyReusePeriodSeconds is zero until a caller sets it, in which case
	// a queue on SSE-KMS reports the documented default.
	KmsDataKeyReusePeriodSeconds int
	// SqsManagedSseDisabled is the inverse of SqsManagedSseEnabled, so a queue
	// persisted before the attribute existed still reads as SSE-SQS enabled,
	// which is the default for new queues.
	SqsManagedSseDisabled bool
	// DeduplicationScope and FifoThroughputLimit are empty on a queue persisted
	// before they existed; FIFO queues then report their defaults.
	DeduplicationScope  string
	FifoThroughputLimit string
}

// Message represents an SQS message.
type Message struct {
	MessageID              string
	ReceiptHandle          string
	Body                   string
	MD5OfBody              string
	Attributes             map[string]string
	MessageAttributes      map[string]MessageAttributeValue
	SentTimestamp          time.Time
	VisibleAt              time.Time
	ReceiveCount           int
	MessageGroupID         string
	MessageDeduplicationID string
	SequenceNumber         string

	// QueueOrder is the message's place among those of the queue holding it, in
	// the order they joined. It is zero on a message persisted before it existed.
	QueueOrder uint64

	// MovedAt is when the message was moved to the dead letter queue holding
	// it, which restarts its enqueue time on a FIFO queue. It is zero on a
	// message that was sent there.
	MovedAt time.Time

	// MessageSystemAttributes holds the system attributes the sender supplied
	// (only AWSTraceHeader today); they are kept to compute the checksum and to
	// carry them to a dead letter queue.
	MessageSystemAttributes map[string]MessageSystemAttributeValue
}

// clone returns a copy of q that shares nothing storage changes.
func (q *Queue) clone() *Queue {
	c := *q
	c.Tags = maps.Clone(q.Tags)

	return &c
}

// clone returns a copy of m that shares nothing with it.
func (m *Message) clone() *Message {
	c := *m
	c.Attributes = maps.Clone(m.Attributes)
	c.MessageAttributes = cloneAttributeValues(m.MessageAttributes)
	c.MessageSystemAttributes = cloneAttributeValues(m.MessageSystemAttributes)

	return &c
}

// cloneAttributeValues copies attrs along with the binary values it holds.
func cloneAttributeValues(attrs map[string]MessageAttributeValue) map[string]MessageAttributeValue {
	c := maps.Clone(attrs)

	for name, v := range c {
		v.BinaryValue = bytes.Clone(v.BinaryValue)
		c[name] = v
	}

	return c
}

// MessageAttributeValue represents a message attribute.
type MessageAttributeValue struct {
	DataType    string `json:"DataType"`
	StringValue string `json:"StringValue,omitempty"`
	BinaryValue []byte `json:"BinaryValue,omitempty"`
}

// MessageSystemAttributeValue represents a message system attribute. It has the
// same wire shape as MessageAttributeValue, so the two share the checksum code.
type MessageSystemAttributeValue = MessageAttributeValue

// JSON Request/Response Types for AWS JSON 1.0 Protocol
// AWS SQS API uses PascalCase for JSON field names.

// CreateQueueRequest is the request for CreateQueue.
type CreateQueueRequest struct {
	QueueName  string            `json:"QueueName"`
	Attributes map[string]string `json:"Attributes,omitempty"`
	Tags       map[string]string `json:"tags,omitempty"`
}

// CreateQueueResponse is the response for CreateQueue.
type CreateQueueResponse struct {
	QueueURL string `json:"QueueUrl"`
}

// DeleteQueueRequest is the request for DeleteQueue.
type DeleteQueueRequest struct {
	QueueURL string `json:"QueueUrl"`
}

// ListQueuesRequest is the request for ListQueues.
type ListQueuesRequest struct {
	QueueNamePrefix string `json:"QueueNamePrefix,omitempty"`
	MaxResults      *int   `json:"MaxResults,omitempty"`
	NextToken       string `json:"NextToken,omitempty"`
}

// ListQueuesResponse is the response for ListQueues.
type ListQueuesResponse struct {
	QueueUrls []string `json:"QueueUrls,omitempty"`
	NextToken string   `json:"NextToken,omitempty"`
}

// GetQueueURLRequest is the request for GetQueueUrl.
type GetQueueURLRequest struct {
	QueueName              string `json:"QueueName"`
	QueueOwnerAWSAccountID string `json:"QueueOwnerAWSAccountId,omitempty"`
}

// GetQueueURLResponse is the response for GetQueueUrl.
type GetQueueURLResponse struct {
	QueueURL string `json:"QueueUrl"`
}

// ListQueueTagsRequest is the request for ListQueueTags.
type ListQueueTagsRequest struct {
	QueueURL string `json:"QueueUrl"`
}

// ListQueueTagsResponse is the response for ListQueueTags.
type ListQueueTagsResponse struct {
	Tags map[string]string `json:"Tags,omitempty"`
}

// TagQueueRequest is the request for TagQueue.
type TagQueueRequest struct {
	QueueURL string            `json:"QueueUrl"`
	Tags     map[string]string `json:"Tags"`
}

// UntagQueueRequest is the request for UntagQueue.
type UntagQueueRequest struct {
	QueueURL string   `json:"QueueUrl"`
	TagKeys  []string `json:"TagKeys"`
}

// SendMessageRequest is the request for SendMessage.
type SendMessageRequest struct {
	QueueURL               string                           `json:"QueueUrl"`
	MessageBody            string                           `json:"MessageBody"`
	DelaySeconds           *int                             `json:"DelaySeconds,omitempty"`
	MessageAttributes      map[string]MessageAttributeValue `json:"MessageAttributes,omitempty"`
	MessageDeduplicationID string                           `json:"MessageDeduplicationId,omitempty"`
	MessageGroupID         string                           `json:"MessageGroupId,omitempty"`

	MessageSystemAttributes map[string]MessageSystemAttributeValue `json:"MessageSystemAttributes,omitempty"`
}

// SendMessageResponse is the response for SendMessage.
type SendMessageResponse struct {
	MessageID                    string `json:"MessageId"`
	MD5OfMessageBody             string `json:"MD5OfMessageBody"`
	MD5OfMessageAttributes       string `json:"MD5OfMessageAttributes,omitempty"`
	MD5OfMessageSystemAttributes string `json:"MD5OfMessageSystemAttributes,omitempty"`
	SequenceNumber               string `json:"SequenceNumber,omitempty"`
}

// SendMessageBatchRequest is the request for SendMessageBatch.
type SendMessageBatchRequest struct {
	QueueURL string                         `json:"QueueUrl"`
	Entries  []SendMessageBatchRequestEntry `json:"Entries"`
}

// SendMessageBatchRequestEntry is an individual entry in a SendMessageBatch request.
type SendMessageBatchRequestEntry struct {
	ID                     string                           `json:"Id"`
	MessageBody            string                           `json:"MessageBody"`
	DelaySeconds           *int                             `json:"DelaySeconds,omitempty"`
	MessageAttributes      map[string]MessageAttributeValue `json:"MessageAttributes,omitempty"`
	MessageDeduplicationID string                           `json:"MessageDeduplicationId,omitempty"`
	MessageGroupID         string                           `json:"MessageGroupId,omitempty"`

	MessageSystemAttributes map[string]MessageSystemAttributeValue `json:"MessageSystemAttributes,omitempty"`
}

// SendMessageBatchResponse is the response for SendMessageBatch.
type SendMessageBatchResponse struct {
	Successful []SendMessageBatchResultEntry `json:"Successful,omitempty"`
	Failed     []BatchResultErrorEntry       `json:"Failed,omitempty"`
}

// SendMessageBatchResultEntry is a successful entry in a SendMessageBatch response.
type SendMessageBatchResultEntry struct {
	ID                           string `json:"Id"`
	MessageID                    string `json:"MessageId"`
	MD5OfMessageBody             string `json:"MD5OfMessageBody"`
	MD5OfMessageAttributes       string `json:"MD5OfMessageAttributes,omitempty"`
	MD5OfMessageSystemAttributes string `json:"MD5OfMessageSystemAttributes,omitempty"`
	SequenceNumber               string `json:"SequenceNumber,omitempty"`
}

// BatchResultErrorEntry is a failed entry in a batch response.
type BatchResultErrorEntry struct {
	ID          string `json:"Id"`
	SenderFault bool   `json:"SenderFault"`
	Code        string `json:"Code"`
	Message     string `json:"Message,omitempty"`
}

// ReceiveMessageRequest is the request for ReceiveMessage.
type ReceiveMessageRequest struct {
	QueueURL                string   `json:"QueueUrl"`
	AttributeNames          []string `json:"AttributeNames,omitempty"`
	MaxNumberOfMessages     *int     `json:"MaxNumberOfMessages,omitempty"`
	MessageAttributeNames   []string `json:"MessageAttributeNames,omitempty"`
	ReceiveRequestAttemptID string   `json:"ReceiveRequestAttemptId,omitempty"`
	VisibilityTimeout       *int     `json:"VisibilityTimeout,omitempty"`
	WaitTimeSeconds         *int     `json:"WaitTimeSeconds,omitempty"`

	// MessageSystemAttributeNames supersedes the deprecated AttributeNames.
	MessageSystemAttributeNames []string `json:"MessageSystemAttributeNames,omitempty"`
}

// ReceiveMessageResponse is the response for ReceiveMessage.
type ReceiveMessageResponse struct {
	Messages []MessageResponse `json:"Messages,omitempty"`
}

// MessageResponse represents a message in response.
type MessageResponse struct {
	MessageID              string                           `json:"MessageId"`
	ReceiptHandle          string                           `json:"ReceiptHandle"`
	MD5OfBody              string                           `json:"MD5OfBody"`
	Body                   string                           `json:"Body"`
	Attributes             map[string]string                `json:"Attributes,omitempty"`
	MD5OfMessageAttributes string                           `json:"MD5OfMessageAttributes,omitempty"`
	MessageAttributes      map[string]MessageAttributeValue `json:"MessageAttributes,omitempty"`
}

// DeleteMessageRequest is the request for DeleteMessage.
type DeleteMessageRequest struct {
	QueueURL      string `json:"QueueUrl"`
	ReceiptHandle string `json:"ReceiptHandle"`
}

// DeleteMessageBatchRequest is the request for DeleteMessageBatch.
type DeleteMessageBatchRequest struct {
	QueueURL string                           `json:"QueueUrl"`
	Entries  []DeleteMessageBatchRequestEntry `json:"Entries"`
}

// DeleteMessageBatchRequestEntry is an individual entry in a DeleteMessageBatch request.
type DeleteMessageBatchRequestEntry struct {
	ID            string `json:"Id"`
	ReceiptHandle string `json:"ReceiptHandle"`
}

// DeleteMessageBatchResponse is the response for DeleteMessageBatch.
type DeleteMessageBatchResponse struct {
	Successful []DeleteMessageBatchResultEntry `json:"Successful,omitempty"`
	Failed     []BatchResultErrorEntry         `json:"Failed,omitempty"`
}

// DeleteMessageBatchResultEntry is a successful entry in a DeleteMessageBatch response.
type DeleteMessageBatchResultEntry struct {
	ID string `json:"Id"`
}

// PurgeQueueRequest is the request for PurgeQueue.
type PurgeQueueRequest struct {
	QueueURL string `json:"QueueUrl"`
}

// GetQueueAttributesRequest is the request for GetQueueAttributes.
type GetQueueAttributesRequest struct {
	QueueURL       string   `json:"QueueUrl"`
	AttributeNames []string `json:"AttributeNames,omitempty"`
}

// GetQueueAttributesResponse is the response for GetQueueAttributes.
type GetQueueAttributesResponse struct {
	Attributes map[string]string `json:"Attributes,omitempty"`
}

// SetQueueAttributesRequest is the request for SetQueueAttributes.
type SetQueueAttributesRequest struct {
	QueueURL   string            `json:"QueueUrl"`
	Attributes map[string]string `json:"Attributes"`
}

// ChangeMessageVisibilityRequest is the request for ChangeMessageVisibility.
type ChangeMessageVisibilityRequest struct {
	QueueURL          string `json:"QueueUrl"`
	ReceiptHandle     string `json:"ReceiptHandle"`
	VisibilityTimeout *int   `json:"VisibilityTimeout"`
}

// ChangeMessageVisibilityBatchRequest is the request for ChangeMessageVisibilityBatch.
type ChangeMessageVisibilityBatchRequest struct {
	QueueURL string                                     `json:"QueueUrl"`
	Entries  []ChangeMessageVisibilityBatchRequestEntry `json:"Entries"`
}

// ChangeMessageVisibilityBatchRequestEntry is an individual entry.
type ChangeMessageVisibilityBatchRequestEntry struct {
	ID            string `json:"Id"`
	ReceiptHandle string `json:"ReceiptHandle"`
	// VisibilityTimeout is optional: nil stands for the queue's.
	VisibilityTimeout *int `json:"VisibilityTimeout,omitempty"`
}

// ChangeMessageVisibilityBatchResponse is the response for ChangeMessageVisibilityBatch.
type ChangeMessageVisibilityBatchResponse struct {
	Successful []ChangeMessageVisibilityBatchResultEntry `json:"Successful,omitempty"`
	Failed     []BatchResultErrorEntry                   `json:"Failed,omitempty"`
}

// ChangeMessageVisibilityBatchResultEntry is a successful entry.
type ChangeMessageVisibilityBatchResultEntry struct {
	ID string `json:"Id"`
}

// ErrorResponse represents an SQS error response in JSON format.
type ErrorResponse struct {
	Type    string `json:"__type"`
	Message string `json:"message"`
}

// AddPermissionRequest is the request for AddPermission.
type AddPermissionRequest struct {
	QueueURL      string   `json:"QueueUrl"`
	Label         string   `json:"Label"`
	AWSAccountIDs []string `json:"AWSAccountIds"`
	Actions       []string `json:"Actions"`
}

// RemovePermissionRequest is the request for RemovePermission.
type RemovePermissionRequest struct {
	QueueURL string `json:"QueueUrl"`
	Label    string `json:"Label"`
}

// ListDeadLetterSourceQueuesRequest is the request for ListDeadLetterSourceQueues.
type ListDeadLetterSourceQueuesRequest struct {
	QueueURL   string `json:"QueueUrl"`
	MaxResults *int   `json:"MaxResults,omitempty"`
	NextToken  string `json:"NextToken,omitempty"`
}

// ListDeadLetterSourceQueuesResponse is the response for ListDeadLetterSourceQueues.
type ListDeadLetterSourceQueuesResponse struct {
	// QueueURLs starts with a lower case letter in the SQS model.
	QueueURLs []string `json:"queueUrls"`
	NextToken string   `json:"NextToken,omitempty"`
}

// StartMessageMoveTaskRequest is the request for StartMessageMoveTask.
type StartMessageMoveTaskRequest struct {
	SourceARN                    string `json:"SourceArn"`
	DestinationARN               string `json:"DestinationArn,omitempty"`
	MaxNumberOfMessagesPerSecond *int   `json:"MaxNumberOfMessagesPerSecond,omitempty"`
}

// StartMessageMoveTaskResponse is the response for StartMessageMoveTask.
type StartMessageMoveTaskResponse struct {
	TaskHandle string `json:"TaskHandle"`
}

// ListMessageMoveTasksRequest is the request for ListMessageMoveTasks.
type ListMessageMoveTasksRequest struct {
	SourceARN  string `json:"SourceArn"`
	MaxResults *int   `json:"MaxResults,omitempty"`
}

// ListMessageMoveTasksResponse is the response for ListMessageMoveTasks.
type ListMessageMoveTasksResponse struct {
	Results []ListMessageMoveTasksResultEntry `json:"Results"`
}

// ListMessageMoveTasksResultEntry describes one message move task.
type ListMessageMoveTasksResultEntry struct {
	// TaskHandle is set on a running task only.
	TaskHandle                        string `json:"TaskHandle,omitempty"`
	Status                            string `json:"Status"`
	SourceARN                         string `json:"SourceArn"`
	DestinationARN                    string `json:"DestinationArn,omitempty"`
	MaxNumberOfMessagesPerSecond      *int   `json:"MaxNumberOfMessagesPerSecond,omitempty"`
	ApproximateNumberOfMessagesMoved  int    `json:"ApproximateNumberOfMessagesMoved"`
	ApproximateNumberOfMessagesToMove int    `json:"ApproximateNumberOfMessagesToMove"`
	FailureReason                     string `json:"FailureReason,omitempty"`
	StartedTimestamp                  int64  `json:"StartedTimestamp"`
}

// CancelMessageMoveTaskRequest is the request for CancelMessageMoveTask.
type CancelMessageMoveTaskRequest struct {
	TaskHandle string `json:"TaskHandle"`
}

// CancelMessageMoveTaskResponse is the response for CancelMessageMoveTask.
type CancelMessageMoveTaskResponse struct {
	ApproximateNumberOfMessagesMoved int `json:"ApproximateNumberOfMessagesMoved"`
}

// policyDocument is a minimal representation of an SQS access policy.
// Statement entries are kept as generic maps so that fields kumo doesn't
// model (e.g. Condition, NotPrincipal) written via a raw SetQueueAttributes
// Policy value are preserved verbatim across AddPermission/RemovePermission
// calls.
type policyDocument struct {
	Version   string           `json:"Version"`
	ID        string           `json:"Id,omitempty"`
	Statement policyStatements `json:"Statement"`
}
