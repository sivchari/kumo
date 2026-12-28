package sqs

import (
	"cmp"
	"context"
	"crypto/md5" //nolint:gosec // MD5 is required by SQS spec for message body hash
	"encoding/hex"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/service"
)

// systemAttributeAWSTraceHeader is the only message system attribute SQS
// supports, and dataTypeString the only type it accepts for it.
const (
	systemAttributeAWSTraceHeader = "AWSTraceHeader"
	dataTypeString                = "String"
)

// Names of the system attributes SQS reports on a received message, besides
// the receive counters and timestamps.
const (
	systemAttributeSenderID                 = "SenderId"
	systemAttributeMessageGroupID           = "MessageGroupId"
	systemAttributeMessageDeduplicationID   = "MessageDeduplicationId"
	systemAttributeSequenceNumber           = "SequenceNumber"
	systemAttributeDeadLetterQueueSourceArn = "DeadLetterQueueSourceArn"
)

// SendOption configures optional parameters of Storage.SendMessage.
type SendOption func(*sendOptions)

type sendOptions struct {
	systemAttributes map[string]MessageSystemAttributeValue
	serviceDelivery  bool

	// messageTimer is the message's own DelaySeconds, nil when the sender set none.
	messageTimer *int
}

// newSendOptions applies opts. A non-zero delaySeconds is a message timer too;
// zero stands for none, which only WithMessageTimer can tell from a timer of 0.
func newSendOptions(delaySeconds int, opts []SendOption) sendOptions {
	var o sendOptions
	if delaySeconds != 0 {
		o.messageTimer = &delaySeconds
	}

	for _, opt := range opts {
		opt(&o)
	}

	return o
}

// delay returns how long a new message stays hidden: its own timer when the
// sender set one, and the queue's DelaySeconds otherwise. A FIFO queue has no
// message timers, so the 0 it accepts as one leaves the queue's delay in force.
func (o *sendOptions) delay(queue *Queue) int {
	if o.messageTimer != nil && !queue.FifoQueue {
		return *o.messageTimer
	}

	return queue.DelaySeconds
}

// validateMessageTimer refuses a message timer outside 0 to 900 seconds, and on
// a FIFO queue any but 0. AWS documents both restrictions but not the wording of
// the errors, which follows the one LocalStack and moto report.
func (o *sendOptions) validateMessageTimer(queue *Queue) error {
	if o.messageTimer == nil {
		return nil
	}

	seconds := *o.messageTimer
	refuse := func(reason string) error {
		return invalidParameterValueError(strconv.Itoa(seconds), queueAttrDelaySeconds, reason)
	}

	switch {
	case seconds < 0 || seconds > maxDelaySeconds:
		return refuse(fmt.Sprintf("DelaySeconds must be >= 0 and <= %d.", maxDelaySeconds))
	case seconds != 0 && queue.FifoQueue:
		return refuse("The request include parameter that is not valid for this queue type.")
	default:
		return nil
	}
}

// WithMessageTimer sets the message's own DelaySeconds, which overrides the
// queue's even when it is zero. A nil seconds leaves the queue's in force.
func WithMessageTimer(seconds *int) SendOption {
	return func(o *sendOptions) {
		if seconds != nil {
			o.messageTimer = seconds
		}
	}
}

// WithMessageSystemAttributes attaches message system attributes to the message.
func WithMessageSystemAttributes(attrs map[string]MessageSystemAttributeValue) SendOption {
	return func(o *sendOptions) { o.systemAttributes = attrs }
}

// WithServiceDelivery marks the send as a delivery another service makes for a
// resource of its own, such as an SNS notification. The queue's
// MaximumMessageSize bounds the requests a client makes of SQS, not what the
// sending service already accepted under its own limits, so it does not apply.
func WithServiceDelivery() SendOption {
	return func(o *sendOptions) { o.serviceDelivery = true }
}

// messageSize is the size SQS weighs against MaximumMessageSize: the body plus
// every part of every message attribute, name, data type and value alike.
// System attributes do not count.
func messageSize(body string, attrs map[string]MessageAttributeValue) int {
	size := len(body)

	for name, attr := range attrs {
		size += len(name) + len(attr.DataType) + len(attr.StringValue) + len(attr.BinaryValue)
	}

	return size
}

// messageTooLongError refuses a message over the queue's MaximumMessageSize. SQS
// words it differently for a single send and for one entry of a batch.
func messageTooLongError(maximum int) *QueueError {
	reason := fmt.Sprintf("Message must be shorter than %d bytes.", maximum)

	return &QueueError{
		Code:         errCodeInvalidParameterValue,
		Message:      "One or more parameters are invalid. Reason: " + reason,
		EntryMessage: "One or more parameters cannot be validated. Reason: " + reason,
	}
}

// validateMessageSystemAttributes checks the system attributes of a send request.
//
// AWS documents AWSTraceHeader as the only supported system attribute, with the
// String type and a non-empty value, but not the error code for a violation.
// InvalidParameterValue is an assumption (ElasticMQ reports the same code).
// The trace header format is not validated because AWS does not document the
// error for a malformed value.
func validateMessageSystemAttributes(attrs map[string]MessageSystemAttributeValue) error {
	for _, name := range slices.Sorted(maps.Keys(attrs)) {
		attr := attrs[name]

		switch {
		case name == "":
			return invalidSystemAttribute("Message system attribute name must not be empty.")
		case name != systemAttributeAWSTraceHeader:
			return invalidSystemAttribute(fmt.Sprintf("Message system attribute name %q is not supported. The only supported message system attribute is %s.", name, systemAttributeAWSTraceHeader))
		case attr.DataType != dataTypeString:
			return invalidSystemAttribute(fmt.Sprintf("Message system attribute %q must have the data type %s.", name, dataTypeString))
		case attr.StringValue == "":
			return invalidSystemAttribute(fmt.Sprintf("Message system attribute %q must not have an empty value.", name))
		}
	}

	return nil
}

func invalidSystemAttribute(msg string) error {
	return &QueueError{Code: errCodeInvalidParameterValue, Message: msg}
}

// SendMessage sends a message to a queue.
func (s *MemoryStorage) SendMessage(_ context.Context, queueURL, body string, delaySeconds int, messageAttributes map[string]MessageAttributeValue, messageGroupID, messageDeduplicationID string, opts ...SendOption) (*Message, error) {
	o := newSendOptions(delaySeconds, opts)

	if err := validateMessageSystemAttributes(o.systemAttributes); err != nil {
		return nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	_, qd, err := s.resolveQueueData(queueURL)
	if err != nil {
		return nil, err
	}

	// Judged before validateFIFO, which records the deduplication ID of the
	// message it accepts, so a refused message leaves no trace.
	if maximum := cmp.Or(qd.Queue.MaxMessageSize, defaultMaximumMessageSize); !o.serviceDelivery && messageSize(body, messageAttributes) > maximum {
		return nil, messageTooLongError(maximum)
	}

	if err := o.validateMessageTimer(qd.Queue); err != nil {
		return nil, err
	}

	now := time.Now()

	var sequenceNumber, dedupID, cacheKey string

	if qd.Queue.FifoQueue {
		result, err := qd.validateFIFO(body, messageGroupID, messageDeduplicationID, now)
		if err != nil {
			return nil, err
		}

		if result.Duplicate != nil {
			return acknowledgeDuplicate(result, body, messageAttributes, messageGroupID, o.systemAttributes, now), nil
		}

		sequenceNumber = result.SequenceNumber
		dedupID = result.DedupID
		cacheKey = result.cacheKey
	}

	msg := buildMessage(body, now, o.delay(qd.Queue), messageAttributes, messageGroupID, dedupID, sequenceNumber)
	applySystemAttributes(msg, o.systemAttributes)

	if qd.Queue.FifoQueue {
		qd.rememberDeduplication(cacheKey, msg, now)
	}

	qd.enqueueLocked(msg)

	qd.broadcastLocked()

	s.saveLocked()

	return msg.clone(), nil
}

// acknowledgeDuplicate builds the reply to a send whose deduplication ID SQS
// already accepted: the original MessageId and SequenceNumber, with the
// checksums of this request. The message is not enqueued.
func acknowledgeDuplicate(result *FifoResult, body string, messageAttributes map[string]MessageAttributeValue, messageGroupID string, systemAttributes map[string]MessageSystemAttributeValue, now time.Time) *Message {
	msg := buildMessage(body, now, 0, messageAttributes, messageGroupID, result.DedupID, result.Duplicate.SequenceNumber)
	msg.MessageID = result.Duplicate.MessageID
	applySystemAttributes(msg, systemAttributes)

	return msg
}

// applySystemAttributes records the sender's system attributes on msg and
// exposes AWSTraceHeader through Attributes, which is where ReceiveMessage
// returns system attributes from.
func applySystemAttributes(msg *Message, attrs map[string]MessageSystemAttributeValue) {
	if len(attrs) == 0 {
		return
	}

	msg.MessageSystemAttributes = attrs

	if trace, ok := attrs[systemAttributeAWSTraceHeader]; ok {
		msg.Attributes[systemAttributeAWSTraceHeader] = trace.StringValue
	}
}

// md5OfMessageSystemAttributes returns the MD5 of the message system
// attributes, which SQS computes the same way as for message attributes.
func md5OfMessageSystemAttributes(attrs map[string]MessageSystemAttributeValue) string {
	return md5OfMessageAttributes(attrs)
}

// md5OfMessageAttributes returns the MD5 of the message attributes as SQS
// computes it: names sorted, then each name, data type and value written with
// a 4-byte length prefix, and a transport byte (1 string, 2 binary) before the
// value. SDKs that verify checksums (Java v2) reject responses without it.
func md5OfMessageAttributes(attrs map[string]MessageAttributeValue) string {
	if len(attrs) == 0 {
		return ""
	}

	h := md5.New() //nolint:gosec // MD5 is required by SQS spec
	writeLen := func(b []byte) {
		n := len(b)
		h.Write([]byte{byte(n >> 24 & 0xff), byte(n >> 16 & 0xff), byte(n >> 8 & 0xff), byte(n & 0xff)})
		h.Write(b)
	}

	for _, name := range slices.Sorted(maps.Keys(attrs)) {
		attr := attrs[name]
		writeLen([]byte(name))
		writeLen([]byte(attr.DataType))

		if strings.HasPrefix(attr.DataType, "Binary") {
			h.Write([]byte{2})
			writeLen(attr.BinaryValue)
		} else {
			h.Write([]byte{1})
			writeLen([]byte(attr.StringValue))
		}
	}

	return hex.EncodeToString(h.Sum(nil))
}

// buildMessage creates a new Message with the given parameters.
// messageDeduplicationID is the effective ID (explicit or content-based) and is
// empty for standard queues.
func buildMessage(body string, now time.Time, delay int, messageAttributes map[string]MessageAttributeValue, messageGroupID, messageDeduplicationID, sequenceNumber string) *Message {
	// MD5 is required by SQS specification for message body hash.
	md5Hash := md5.Sum([]byte(body)) //nolint:gosec // MD5 is required by SQS spec

	attrs := map[string]string{
		systemAttributeSenderID:            service.AccountID(),
		"SentTimestamp":                    fmt.Sprintf("%d", now.UnixMilli()),
		"ApproximateReceiveCount":          "0",
		"ApproximateFirstReceiveTimestamp": "",
	}

	if messageGroupID != "" {
		attrs[systemAttributeMessageGroupID] = messageGroupID
	}

	if messageDeduplicationID != "" {
		attrs[systemAttributeMessageDeduplicationID] = messageDeduplicationID
	}

	if sequenceNumber != "" {
		attrs[systemAttributeSequenceNumber] = sequenceNumber
	}

	return &Message{
		MessageID:              uuid.New().String(),
		Body:                   body,
		MD5OfBody:              hex.EncodeToString(md5Hash[:]),
		MessageAttributes:      messageAttributes,
		SentTimestamp:          now,
		VisibleAt:              now.Add(time.Duration(delay) * time.Second),
		MessageGroupID:         messageGroupID,
		MessageDeduplicationID: messageDeduplicationID,
		SequenceNumber:         sequenceNumber,
		Attributes:             attrs,
	}
}
