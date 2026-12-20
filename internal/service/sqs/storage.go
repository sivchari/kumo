package sqs

import (
	"context"
	"crypto/md5" //nolint:gosec // MD5 is required by SQS spec for message body hash
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/awsname"
	"github.com/sivchari/kumo/internal/service"
	"github.com/sivchari/kumo/internal/storage"
)

// DeduplicationEntry holds deduplication information for FIFO queues.
type DeduplicationEntry struct {
	MessageID string    `json:"messageId"`
	ExpiresAt time.Time `json:"expiresAt"`
}

// Storage defines the interface for SQS storage operations.
type Storage interface {
	CreateQueue(ctx context.Context, name string, attributes, tags map[string]string) (*Queue, error)
	DeleteQueue(ctx context.Context, queueURL string) error
	ListQueues(ctx context.Context, prefix string) ([]string, error)
	GetQueueURL(ctx context.Context, name string) (string, error)
	GetQueue(ctx context.Context, queueURL string) (*Queue, error)
	ListQueueTags(ctx context.Context, queueURL string) (map[string]string, error)
	TagQueue(ctx context.Context, queueURL string, tags map[string]string) error
	UntagQueue(ctx context.Context, queueURL string, tagKeys []string) error
	SendMessage(ctx context.Context, queueURL, body string, delaySeconds int, messageAttributes map[string]MessageAttributeValue, messageGroupID, messageDeduplicationID string, opts ...SendOption) (*Message, error)
	ReceiveMessage(ctx context.Context, queueURL string, maxMessages, visibilityTimeout int, waitTimeSeconds *int) ([]*Message, error)
	DeleteMessage(ctx context.Context, queueURL, receiptHandle string) error
	ChangeMessageVisibility(ctx context.Context, queueURL, receiptHandle string, visibilityTimeout int) error
	PurgeQueue(ctx context.Context, queueURL string) error
	GetQueueAttributes(ctx context.Context, queueURL string, attributeNames []string) (map[string]string, error)
	SetQueueAttributes(ctx context.Context, queueURL string, attributes map[string]string) error
	AddPermission(ctx context.Context, queueURL, label string, awsAccountIDs, actions []string) error
	RemovePermission(ctx context.Context, queueURL, label string) error
}

// QueueError represents an SQS queue error.
type QueueError struct {
	Code    string
	Message string
}

func (e *QueueError) Error() string {
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

// Attribute value for boolean true.
const attrValueTrue = "true"

// Common error codes shared across QueueError instances.
const (
	errCodeInvalidParameterValue = "InvalidParameterValue"
	errCodeInvalidAttributeValue = "InvalidAttributeValue"
	errCodeMissingParameter      = "MissingParameter"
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

// Bounds SQS accepts for WaitTimeSeconds and ReceiveMessageWaitTimeSeconds.
const (
	minReceiveWaitSeconds = 0
	maxReceiveWaitSeconds = 20
)

// attrPolicy is the GetQueueAttributes/SetQueueAttributes attribute name for
// a queue's access policy document.
const attrPolicy = "Policy"

// Common error codes.
var (
	ErrQueueAlreadyExists   = &QueueError{Code: "QueueAlreadyExists", Message: "A queue with this name already exists"}
	ErrQueueDoesNotExist    = &QueueError{Code: "AWS.SimpleQueueService.NonExistentQueue", Message: "The specified queue does not exist"}
	ErrReceiptHandleInvalid = &QueueError{Code: "ReceiptHandleIsInvalid", Message: "The receipt handle is not valid"}
	ErrMessageNotInflight   = &QueueError{Code: "MessageNotInflight", Message: "The message is not in flight"}
)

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

// MemoryStorage implements Storage using in-memory maps.
type MemoryStorage struct {
	mu      sync.RWMutex          `json:"-"`
	Queues  map[string]*QueueData `json:"queues"`
	baseURL string
	dataDir string
}

// QueueData holds all data associated with a single SQS queue.
type QueueData struct {
	Queue              *Queue                        `json:"queue"`
	Messages           []*Message                    `json:"messages"`
	Inflight           map[string]*Message           `json:"inflight,omitempty"` // receiptHandle -> message
	DeduplicationCache map[string]DeduplicationEntry `json:"-"`                  // deduplicationID -> entry (FIFO only)
	SequenceCounter    uint64                        `json:"sequenceCounter"`    // Per-queue sequence number (FIFO only)
	notify             chan struct{}                 // closed and replaced when a queue mutation may make a message receivable; time passing is not a mutation, see nextVisibleAt
}

// broadcastLocked wakes every receiver currently long polling on the queue.
// Call it after a mutation that may make a message receivable: a send, a
// visibility change, a FIFO delete that unlocks a message group, or a move to
// a dead letter queue. It closes the current notify channel and installs a
// fresh one for the next change, so all waiters that captured the old channel
// are released at once (a send on a buffered channel would wake only one of
// them). Time passing is not a mutation; receivers cover it with nextVisibleAt.
// The caller must hold MemoryStorage.mu for writing.
func (qd *QueueData) broadcastLocked() {
	if qd.notify != nil {
		close(qd.notify)
	}

	qd.notify = make(chan struct{})
}

// queueBaseURL returns the base URL queue URLs are built from; an empty
// configured value follows the address the server listens on.
func (s *MemoryStorage) queueBaseURL() string {
	if s.baseURL != "" {
		return s.baseURL
	}

	return service.BaseURL()
}

// NewMemoryStorage creates a new in-memory SQS storage. An empty baseURL
// resolves to service.BaseURL at use time.
func NewMemoryStorage(baseURL string, opts ...Option) *MemoryStorage {
	s := &MemoryStorage{
		Queues:  make(map[string]*QueueData),
		baseURL: baseURL,
	}
	for _, o := range opts {
		o(s)
	}

	if s.dataDir != "" {
		_ = storage.Load(s.dataDir, "sqs", s)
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

	if s.Queues == nil {
		s.Queues = make(map[string]*QueueData)
	}

	// Non-persisted fields (json:"-" / unexported) are zero after unmarshal;
	// re-init so ReceiveMessage doesn't panic on a nil map.
	for _, qd := range s.Queues {
		if qd == nil {
			continue
		}

		if qd.Inflight == nil {
			qd.Inflight = make(map[string]*Message)
		}

		if qd.notify == nil {
			qd.notify = make(chan struct{})
		}

		if qd.Queue != nil && qd.Queue.FifoQueue && qd.DeduplicationCache == nil {
			qd.DeduplicationCache = make(map[string]DeduplicationEntry)
		}
	}

	return nil
}

// saveLocked persists the current state to disk while the caller holds the lock.
func (s *MemoryStorage) saveLocked() {
	if s.dataDir == "" {
		return
	}

	storage.ScheduleSave(s.dataDir, "sqs", s.MarshalJSON)
}

// Close saves the storage state to disk if persistence is enabled.
func (s *MemoryStorage) Close() error {
	if s.dataDir == "" {
		return nil
	}

	if err := storage.Save(s.dataDir, "sqs", s); err != nil {
		return fmt.Errorf("failed to save: %w", err)
	}

	return nil
}

// resolveQueueData finds a queue by URL, tolerating hostname differences.
// It must be called with s.mu held.
func (s *MemoryStorage) resolveQueueData(queueURL string) (string, *QueueData, error) {
	// Fast path: exact match.
	if qd, exists := s.Queues[queueURL]; exists {
		return queueURL, qd, nil
	}

	// Slow path: match by URL path to handle hostname differences
	// (e.g., localhost:4566 vs kumo:4566).
	parsed, err := url.Parse(queueURL)
	if err != nil {
		return "", nil, ErrQueueDoesNotExist
	}

	for storedURL, qd := range s.Queues {
		storedParsed, err := url.Parse(storedURL)
		if err != nil {
			continue
		}

		if storedParsed.Path == parsed.Path {
			return storedURL, qd, nil
		}
	}

	return "", nil, ErrQueueDoesNotExist
}

// CreateQueue creates a new queue.
func (s *MemoryStorage) CreateQueue(_ context.Context, name string, attributes, tags map[string]string) (*Queue, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := validateCreateQueue(name, attributes); err != nil {
		return nil, err
	}

	queueURL := fmt.Sprintf("%s/%s/%s", s.queueBaseURL(), service.AccountID(), name)

	if qd, exists := s.Queues[queueURL]; exists {
		return qd.Queue, nil
	}

	isFifo := strings.HasSuffix(name, ".fifo")
	if attributes["FifoQueue"] == attrValueTrue && !isFifo {
		return nil, &QueueError{
			Code:    errCodeInvalidParameterValue,
			Message: "The queue name must end with .fifo for FIFO queues",
		}
	}

	now := time.Now()
	queue := &Queue{
		Name:                      name,
		URL:                       queueURL,
		ARN:                       fmt.Sprintf("arn:aws:sqs:us-east-1:%s:%s", service.AccountID(), name),
		Tags:                      maps.Clone(tags),
		CreatedTimestamp:          now,
		LastModifiedTimestamp:     now,
		VisibilityTimeout:         30,
		MessageRetentionPeriod:    345600,
		DelaySeconds:              0,
		MaxMessageSize:            262144,
		ReceiveWaitTimeSeconds:    0,
		FifoQueue:                 isFifo,
		ContentBasedDeduplication: attributes["ContentBasedDeduplication"] == attrValueTrue,
	}

	applyQueueAttributes(queue, attributes)

	qd := &QueueData{
		Queue:    queue,
		Messages: make([]*Message, 0),
		Inflight: make(map[string]*Message),
		notify:   make(chan struct{}),
	}

	if isFifo {
		qd.DeduplicationCache = make(map[string]DeduplicationEntry)
	}

	s.Queues[queueURL] = qd

	s.saveLocked()

	return queue, nil
}

// validateCreateQueue checks the queue name and attributes of a CreateQueue call.
func validateCreateQueue(name string, attributes map[string]string) error {
	if !isValidQueueName(name) {
		return &QueueError{
			Code:    errCodeInvalidParameterValue,
			Message: "Queue name contains invalid characters",
		}
	}

	return validateQueueAttributes(attributes)
}

func isValidQueueName(name string) bool {
	return awsname.IsValidMessagingResource(name, 80)
}

// DeleteQueue deletes a queue.
func (s *MemoryStorage) DeleteQueue(_ context.Context, queueURL string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	storedURL, _, err := s.resolveQueueData(queueURL)
	if err != nil {
		return err
	}

	delete(s.Queues, storedURL)

	s.saveLocked()

	return nil
}

// ListQueues lists all queues.
func (s *MemoryStorage) ListQueues(_ context.Context, prefix string) ([]string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	urls := make([]string, 0, len(s.Queues))

	for url, qd := range s.Queues {
		if prefix == "" || len(qd.Queue.Name) >= len(prefix) && qd.Queue.Name[:len(prefix)] == prefix {
			urls = append(urls, url)
		}
	}

	return urls, nil
}

// GetQueueURL gets the URL for a queue by name.
func (s *MemoryStorage) GetQueueURL(_ context.Context, name string) (string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	for url, qd := range s.Queues {
		if qd.Queue.Name == name {
			return url, nil
		}
	}

	return "", ErrQueueDoesNotExist
}

// GetQueue gets a queue by URL.
func (s *MemoryStorage) GetQueue(_ context.Context, queueURL string) (*Queue, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	_, qd, err := s.resolveQueueData(queueURL)
	if err != nil {
		return nil, err
	}

	return qd.Queue, nil
}

// ListQueueTags gets the tags for a queue.
func (s *MemoryStorage) ListQueueTags(_ context.Context, queueURL string) (map[string]string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	_, qd, err := s.resolveQueueData(queueURL)
	if err != nil {
		return nil, err
	}

	return maps.Clone(qd.Queue.Tags), nil
}

// TagQueue adds or updates tags for a queue.
func (s *MemoryStorage) TagQueue(_ context.Context, queueURL string, tags map[string]string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	_, qd, err := s.resolveQueueData(queueURL)
	if err != nil {
		return err
	}

	if qd.Queue.Tags == nil {
		qd.Queue.Tags = make(map[string]string, len(tags))
	}

	maps.Copy(qd.Queue.Tags, tags)

	qd.Queue.LastModifiedTimestamp = time.Now()

	s.saveLocked()

	return nil
}

// UntagQueue removes tags from a queue.
func (s *MemoryStorage) UntagQueue(_ context.Context, queueURL string, tagKeys []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	_, qd, err := s.resolveQueueData(queueURL)
	if err != nil {
		return err
	}

	for _, key := range tagKeys {
		delete(qd.Queue.Tags, key)
	}

	qd.Queue.LastModifiedTimestamp = time.Now()

	s.saveLocked()

	return nil
}

// FifoResult holds the result of FIFO validation and deduplication.
type FifoResult struct {
	SequenceNumber string   `json:"sequenceNumber"`
	DedupID        string   `json:"dedupId"`
	ExistingMsg    *Message `json:"existingMsg"`
}

// validateFIFO validates FIFO queue requirements and handles deduplication.
func (qd *QueueData) validateFIFO(body, messageGroupID, messageDeduplicationID string, now time.Time) (*FifoResult, error) {
	if messageGroupID == "" {
		return nil, &QueueError{
			Code:    errCodeMissingParameter,
			Message: "The request must contain the parameter MessageGroupId",
		}
	}

	dedupID := messageDeduplicationID
	if dedupID == "" {
		if qd.Queue.ContentBasedDeduplication {
			hash := sha256.Sum256([]byte(body))
			dedupID = hex.EncodeToString(hash[:])
		} else {
			return nil, &QueueError{
				Code:    errCodeInvalidParameterValue,
				Message: "The queue should either have ContentBasedDeduplication enabled or MessageDeduplicationId provided explicitly",
			}
		}
	}

	for id, entry := range qd.DeduplicationCache {
		if now.After(entry.ExpiresAt) {
			delete(qd.DeduplicationCache, id)
		}
	}

	// Check deduplication cache (5-minute window).
	if entry, exists := qd.DeduplicationCache[dedupID]; exists {
		for _, msg := range qd.Messages {
			if msg.MessageID == entry.MessageID {
				return &FifoResult{ExistingMsg: msg}, nil
			}
		}
	}

	qd.SequenceCounter++

	qd.DeduplicationCache[dedupID] = DeduplicationEntry{
		MessageID: "",
		ExpiresAt: now.Add(5 * time.Minute),
	}

	return &FifoResult{
		SequenceNumber: fmt.Sprintf("%d", qd.SequenceCounter),
		DedupID:        dedupID,
	}, nil
}

// lockedMessageGroups returns the set of MessageGroupIDs that have in-flight
// messages. Returns nil for non-FIFO queues.
func (qd *QueueData) lockedMessageGroups() map[string]struct{} {
	if !qd.Queue.FifoQueue {
		return nil
	}

	locked := make(map[string]struct{})

	for _, msg := range qd.Inflight {
		if msg.MessageGroupID != "" {
			locked[msg.MessageGroupID] = struct{}{}
		}
	}

	return locked
}

// messageCounts splits the queue's not-inflight messages into the ones a
// ReceiveMessage can return now and the ones still waiting out their delay.
// SQS reports them separately: ApproximateNumberOfMessages counts only messages
// available for retrieval, and delayed ones are reported by
// ApproximateNumberOfMessagesDelayed instead.
func (qd *QueueData) messageCounts(now time.Time) (visible, delayed int) {
	for _, msg := range qd.Messages {
		if msg.VisibleAt.After(now) {
			delayed++

			continue
		}

		visible++
	}

	return visible, delayed
}

// nextVisibleAt returns the earliest time after now at which a message in
// Messages or Inflight becomes receivable, or the zero Time if there is none.
// Messages whose VisibleAt has already passed are skipped: they are receivable
// now, or held back by a FIFO group lock that only a mutation can release.
func (qd *QueueData) nextVisibleAt(now time.Time) time.Time {
	var next time.Time

	consider := func(visibleAt time.Time) {
		if visibleAt.After(now) && (next.IsZero() || visibleAt.Before(next)) {
			next = visibleAt
		}
	}

	for _, msg := range qd.Messages {
		consider(msg.VisibleAt)
	}

	for _, msg := range qd.Inflight {
		consider(msg.VisibleAt)
	}

	return next
}

// updateFIFOCache updates the deduplication cache with the message ID.
func (qd *QueueData) updateFIFOCache(dedupID, messageID string) {
	entry := qd.DeduplicationCache[dedupID]
	entry.MessageID = messageID
	qd.DeduplicationCache[dedupID] = entry
}

// SendOption configures optional parameters of Storage.SendMessage.
type SendOption func(*sendOptions)

type sendOptions struct {
	systemAttributes map[string]MessageSystemAttributeValue
}

// WithMessageSystemAttributes attaches message system attributes to the message.
func WithMessageSystemAttributes(attrs map[string]MessageSystemAttributeValue) SendOption {
	return func(o *sendOptions) { o.systemAttributes = attrs }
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
	var o sendOptions
	for _, opt := range opts {
		opt(&o)
	}

	if err := validateMessageSystemAttributes(o.systemAttributes); err != nil {
		return nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	_, qd, err := s.resolveQueueData(queueURL)
	if err != nil {
		return nil, err
	}

	now := time.Now()
	delay := delaySeconds

	if delay == 0 {
		delay = qd.Queue.DelaySeconds
	}

	var sequenceNumber, dedupID string

	if qd.Queue.FifoQueue {
		result, err := qd.validateFIFO(body, messageGroupID, messageDeduplicationID, now)
		if err != nil {
			return nil, err
		}

		if result.ExistingMsg != nil {
			return result.ExistingMsg, nil
		}

		sequenceNumber = result.SequenceNumber
		dedupID = result.DedupID
	}

	msg := buildMessage(body, now, delay, messageAttributes, messageGroupID, dedupID, sequenceNumber)
	applySystemAttributes(msg, o.systemAttributes)

	if qd.Queue.FifoQueue {
		qd.updateFIFOCache(dedupID, msg.MessageID)
	}

	qd.Messages = append(qd.Messages, msg)

	qd.broadcastLocked()

	s.saveLocked()

	return msg, nil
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

// ReceiveMessage receives messages from a queue.
// The long-poll duration is waitTimeSeconds when the caller sent one, and the
// queue's ReceiveMessageWaitTimeSeconds when it did not; a duration above zero
// makes the call wait for a message to arrive.
func (s *MemoryStorage) ReceiveMessage(ctx context.Context, queueURL string, maxMessages, visibilityTimeout int, waitTimeSeconds *int) ([]*Message, error) {
	wait, err := s.receiveWaitTime(queueURL, waitTimeSeconds)
	if err != nil {
		return nil, err
	}

	// Try to receive messages immediately.
	result, notify, visibleAt, err := s.receiveMessagesLocked(queueURL, maxMessages, visibilityTimeout)
	if err != nil {
		return nil, err
	}

	if len(result) > 0 || wait <= 0 {
		return result, nil
	}

	// Long polling: wait for messages or timeout.
	timer := time.NewTimer(time.Duration(wait) * time.Second)
	defer timer.Stop()

	for {
		// A nil channel is never selected, so no message to wait for means no wake-up.
		var visible <-chan time.Time
		if !visibleAt.IsZero() {
			visible = time.After(time.Until(visibleAt))
		}

		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("receive message cancelled: %w", ctx.Err())
		case <-timer.C:
			return []*Message{}, nil
		case <-notify: // a mutation may have made a message receivable
		case <-visible: // a delay or visibility timeout has run out
		}

		// Both inputs are replaced: the woken notify channel is closed and
		// would spin the loop, and visibleAt is now in the past.
		result, notify, visibleAt, err = s.receiveMessagesLocked(queueURL, maxMessages, visibilityTimeout)
		if err != nil {
			return nil, err
		}

		if len(result) > 0 {
			return result, nil
		}
	}
}

// receiveWaitTime resolves the long-poll duration for a receive: the caller's
// WaitTimeSeconds when it sent one, and the queue's ReceiveMessageWaitTimeSeconds
// when the field was omitted, which is what SQS does. A caller that sends 0
// explicitly still gets an immediate return.
func (s *MemoryStorage) receiveWaitTime(queueURL string, requested *int) (int, error) {
	if requested != nil {
		if *requested < minReceiveWaitSeconds || *requested > maxReceiveWaitSeconds {
			return 0, &QueueError{
				Code:    errCodeInvalidParameterValue,
				Message: fmt.Sprintf("Value %d for parameter WaitTimeSeconds is invalid. Reason: Must be >= %d and <= %d, if provided.", *requested, minReceiveWaitSeconds, maxReceiveWaitSeconds),
			}
		}

		return *requested, nil
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	_, qd, err := s.resolveQueueData(queueURL)
	if err != nil {
		return 0, err
	}

	return qd.Queue.ReceiveWaitTimeSeconds, nil
}

// receiveMessagesLocked attempts to receive messages while holding the lock.
// Returns what long polling waits on if no messages are available: the notify
// channel and the time the next message becomes visible (zero if none will).
// Both are read under the same lock as the delivery, so no change is missed.
func (s *MemoryStorage) receiveMessagesLocked(queueURL string, maxMessages, visibilityTimeout int) ([]*Message, <-chan struct{}, time.Time, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	_, qd, err := s.resolveQueueData(queueURL)
	if err != nil {
		return nil, nil, time.Time{}, err
	}

	if visibilityTimeout == 0 {
		visibilityTimeout = qd.Queue.VisibilityTimeout
	}

	now := time.Now()

	s.requeueExpiredMessages(qd, now)

	result := make([]*Message, 0, maxMessages)
	remaining := make([]*Message, 0, len(qd.Messages))

	lockedGroups := qd.lockedMessageGroups()

	for _, msg := range qd.Messages {
		if len(result) >= maxMessages {
			remaining = append(remaining, msg)

			continue
		}

		if msg.VisibleAt.After(now) {
			remaining = append(remaining, msg)

			continue
		}

		if lockedGroups != nil && msg.MessageGroupID != "" {
			if _, locked := lockedGroups[msg.MessageGroupID]; locked {
				remaining = append(remaining, msg)

				continue
			}
		}

		if s.deliverMessage(qd, msg, now, visibilityTimeout) {
			result = append(result, msg)
		}
	}

	qd.Messages = remaining

	s.saveLocked()

	return result, qd.notify, qd.nextVisibleAt(now), nil
}

// deliverMessage makes a message invisible and adds it to inflight.
// Returns true if delivered, false if moved to DLQ. Must be called under lock.
func (s *MemoryStorage) deliverMessage(qd *QueueData, msg *Message, now time.Time, visibilityTimeout int) bool {
	msg.ReceiptHandle = uuid.New().String()
	msg.VisibleAt = now.Add(time.Duration(visibilityTimeout) * time.Second)
	msg.ReceiveCount++
	msg.Attributes["ApproximateReceiveCount"] = fmt.Sprintf("%d", msg.ReceiveCount)

	if msg.Attributes["ApproximateFirstReceiveTimestamp"] == "" {
		msg.Attributes["ApproximateFirstReceiveTimestamp"] = fmt.Sprintf("%d", now.UnixMilli())
	}

	if qd.Queue.MaxReceiveCount > 0 && msg.ReceiveCount > qd.Queue.MaxReceiveCount {
		s.moveToDeadLetterQueue(qd.Queue.ARN, qd.Queue.DeadLetterTargetArn, msg)

		return false
	}

	qd.Inflight[msg.ReceiptHandle] = msg

	return true
}

// ChangeMessageVisibility changes the visibility timeout of an inflight message.
func (s *MemoryStorage) ChangeMessageVisibility(_ context.Context, queueURL, receiptHandle string, visibilityTimeout int) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	_, qd, err := s.resolveQueueData(queueURL)
	if err != nil {
		return err
	}

	msg, exists := qd.Inflight[receiptHandle]
	if !exists {
		return ErrReceiptHandleInvalid
	}

	msg.VisibleAt = time.Now().Add(time.Duration(visibilityTimeout) * time.Second)

	qd.broadcastLocked()

	s.saveLocked()

	return nil
}

// DeleteMessage deletes a message from a queue.
func (s *MemoryStorage) DeleteMessage(_ context.Context, queueURL, receiptHandle string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	_, qd, err := s.resolveQueueData(queueURL)
	if err != nil {
		return err
	}

	if _, exists := qd.Inflight[receiptHandle]; !exists {
		return ErrReceiptHandleInvalid
	}

	delete(qd.Inflight, receiptHandle)

	// Removing the in-flight message releases its FIFO message group lock.
	if qd.Queue.FifoQueue {
		qd.broadcastLocked()
	}

	s.saveLocked()

	return nil
}

// PurgeQueue purges all messages from a queue.
func (s *MemoryStorage) PurgeQueue(_ context.Context, queueURL string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	_, qd, err := s.resolveQueueData(queueURL)
	if err != nil {
		return err
	}

	qd.Messages = make([]*Message, 0)
	qd.Inflight = make(map[string]*Message)

	s.saveLocked()

	return nil
}

// GetQueueAttributes gets queue attributes.
func (s *MemoryStorage) GetQueueAttributes(_ context.Context, queueURL string, attributeNames []string) (map[string]string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	_, qd, err := s.resolveQueueData(queueURL)
	if err != nil {
		return nil, err
	}

	visible, delayed := qd.messageCounts(time.Now())

	q := qd.Queue
	allAttrs := map[string]string{
		"QueueArn":                              q.ARN,
		"CreatedTimestamp":                      fmt.Sprintf("%d", q.CreatedTimestamp.Unix()),
		"LastModifiedTimestamp":                 fmt.Sprintf("%d", q.LastModifiedTimestamp.Unix()),
		"VisibilityTimeout":                     fmt.Sprintf("%d", q.VisibilityTimeout),
		"MessageRetentionPeriod":                fmt.Sprintf("%d", q.MessageRetentionPeriod),
		"DelaySeconds":                          fmt.Sprintf("%d", q.DelaySeconds),
		"MaximumMessageSize":                    fmt.Sprintf("%d", q.MaxMessageSize),
		"ReceiveMessageWaitTimeSeconds":         fmt.Sprintf("%d", q.ReceiveWaitTimeSeconds),
		"ApproximateNumberOfMessages":           fmt.Sprintf("%d", visible),
		"ApproximateNumberOfMessagesDelayed":    fmt.Sprintf("%d", delayed),
		"ApproximateNumberOfMessagesNotVisible": fmt.Sprintf("%d", len(qd.Inflight)),
		"FifoQueue":                             fmt.Sprintf("%t", q.FifoQueue),
		"ContentBasedDeduplication":             fmt.Sprintf("%t", q.ContentBasedDeduplication),
	}

	if q.Policy != "" {
		allAttrs[attrPolicy] = q.Policy
	}

	if q.RedrivePolicy != "" {
		allAttrs["RedrivePolicy"] = q.RedrivePolicy
	}

	if slices.Contains(attributeNames, "All") {
		return allAttrs, nil
	}

	result := make(map[string]string)

	for _, name := range attributeNames {
		if val, ok := allAttrs[name]; ok {
			result[name] = val
		}
	}

	return result, nil
}

// SetQueueAttributes sets queue attributes.
func (s *MemoryStorage) SetQueueAttributes(_ context.Context, queueURL string, attributes map[string]string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	_, qd, err := s.resolveQueueData(queueURL)
	if err != nil {
		return err
	}

	if err := validateQueueAttributes(attributes); err != nil {
		return err
	}

	applyQueueAttributes(qd.Queue, attributes)
	qd.Queue.LastModifiedTimestamp = time.Now()

	s.saveLocked()

	return nil
}

// AddPermission adds a cross-account permission statement to a queue's
// access policy.
func (s *MemoryStorage) AddPermission(_ context.Context, queueURL, label string, awsAccountIDs, actions []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	_, qd, err := s.resolveQueueData(queueURL)
	if err != nil {
		return err
	}

	if len(actions) == 0 {
		return &QueueError{Code: errCodeMissingParameter, Message: "The request must contain the parameter Actions."}
	}

	if len(actions) > policyMaxActionsPerStatement {
		return &QueueError{
			Code:    "OverLimit",
			Message: fmt.Sprintf("%d Actions were found, maximum allowed is %d.", len(actions), policyMaxActionsPerStatement),
		}
	}

	if len(awsAccountIDs) == 0 {
		return &QueueError{
			Code:    errCodeInvalidParameterValue,
			Message: "Value [] for parameter PrincipalId is invalid. Reason: Unable to verify.",
		}
	}

	for _, action := range actions {
		if _, ok := permissionActions[action]; !ok {
			return &QueueError{
				Code:    errCodeInvalidParameterValue,
				Message: fmt.Sprintf("Value SQS:%s for parameter ActionName is invalid. Reason: Only the queue owner is allowed to invoke this action.", action),
			}
		}
	}

	doc, err := parsePolicy(qd.Queue.Policy, qd.Queue.ARN)
	if err != nil {
		return err
	}

	if doc.hasStatement(label) {
		return &QueueError{
			Code:    errCodeInvalidParameterValue,
			Message: fmt.Sprintf("Value %s for parameter Label is invalid. Reason: Already exists.", label),
		}
	}

	doc.Statement = append(doc.Statement, buildPermissionStatement(label, qd.Queue.ARN, awsAccountIDs, actions))

	policy, err := doc.marshal()
	if err != nil {
		return err
	}

	qd.Queue.Policy = policy
	qd.Queue.LastModifiedTimestamp = time.Now()

	s.saveLocked()

	return nil
}

// RemovePermission removes the permission statement identified by label from
// a queue's access policy.
func (s *MemoryStorage) RemovePermission(_ context.Context, queueURL, label string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	_, qd, err := s.resolveQueueData(queueURL)
	if err != nil {
		return err
	}

	doc, err := parsePolicy(qd.Queue.Policy, qd.Queue.ARN)
	if err != nil {
		return err
	}

	if !doc.removeStatement(label) {
		return &QueueError{
			Code:    errCodeInvalidParameterValue,
			Message: fmt.Sprintf("Value %s for parameter Label is invalid. Reason: can't find label on existing policy.", label),
		}
	}

	policy, err := doc.marshal()
	if err != nil {
		return err
	}

	qd.Queue.Policy = policy
	qd.Queue.LastModifiedTimestamp = time.Now()

	s.saveLocked()

	return nil
}

// validateQueueAttributes rejects attribute values SQS refuses, before any of
// them is applied, so a failed call leaves the queue unchanged.
func validateQueueAttributes(attrs map[string]string) error {
	val, ok := attrs["ReceiveMessageWaitTimeSeconds"]
	if !ok {
		return nil
	}

	wait, err := strconv.Atoi(val)
	if err != nil || wait < minReceiveWaitSeconds || wait > maxReceiveWaitSeconds {
		return &QueueError{
			Code:    errCodeInvalidAttributeValue,
			Message: fmt.Sprintf("Invalid value for the parameter ReceiveMessageWaitTimeSeconds. Reason: Must be between %d and %d, if provided.", minReceiveWaitSeconds, maxReceiveWaitSeconds),
		}
	}

	return nil
}

func applyQueueAttributes(q *Queue, attrs map[string]string) {
	for key, val := range attrs {
		switch key {
		case "VisibilityTimeout":
			_, _ = fmt.Sscanf(val, "%d", &q.VisibilityTimeout)
		case "MessageRetentionPeriod":
			_, _ = fmt.Sscanf(val, "%d", &q.MessageRetentionPeriod)
		case "DelaySeconds":
			_, _ = fmt.Sscanf(val, "%d", &q.DelaySeconds)
		case "MaximumMessageSize":
			_, _ = fmt.Sscanf(val, "%d", &q.MaxMessageSize)
		case "ReceiveMessageWaitTimeSeconds":
			_, _ = fmt.Sscanf(val, "%d", &q.ReceiveWaitTimeSeconds)
		case "ContentBasedDeduplication":
			q.ContentBasedDeduplication = val == "true"
		case attrPolicy:
			q.Policy = val
		case "RedrivePolicy":
			q.RedrivePolicy = val
			parseRedrivePolicy(q, val)
		}
	}
}

// redrivePolicy is used for JSON unmarshaling of RedrivePolicy attribute.
type redrivePolicy struct {
	DeadLetterTargetArn string      `json:"deadLetterTargetArn"`
	MaxReceiveCount     json.Number `json:"maxReceiveCount"`
}

// requeueExpiredMessages moves inflight messages whose visibility timeout has
// expired back to the message queue. If the queue has a DLQ configured and the
// message's ReceiveCount has reached MaxReceiveCount, the message is moved to the
// DLQ instead. Must be called under lock.
func (s *MemoryStorage) requeueExpiredMessages(qd *QueueData, now time.Time) {
	for handle, msg := range qd.Inflight {
		if msg.VisibleAt.After(now) {
			continue
		}

		delete(qd.Inflight, handle)

		// Check DLQ redrive policy: if the message has already been received
		// MaxReceiveCount times, move it to the DLQ.
		if qd.Queue.MaxReceiveCount > 0 && msg.ReceiveCount >= qd.Queue.MaxReceiveCount {
			s.moveToDeadLetterQueue(qd.Queue.ARN, qd.Queue.DeadLetterTargetArn, msg)

			continue
		}

		// Prepend the message so it is delivered first.
		qd.Messages = append([]*Message{msg}, qd.Messages...)
	}
}

// moveToDeadLetterQueue moves a message from the queue identified by sourceArn
// to the dead letter queue. Must be called under lock.
func (s *MemoryStorage) moveToDeadLetterQueue(sourceArn, dlqArn string, msg *Message) {
	if dlqArn == "" {
		return
	}

	for _, qd := range s.Queues {
		if qd.Queue.ARN != dlqArn {
			continue
		}

		dlqMsg := &Message{
			MessageID:              msg.MessageID,
			Body:                   msg.Body,
			MD5OfBody:              msg.MD5OfBody,
			Attributes:             maps.Clone(msg.Attributes),
			MessageAttributes:      msg.MessageAttributes,
			SentTimestamp:          msg.SentTimestamp,
			VisibleAt:              time.Now(),
			ReceiveCount:           0,
			MessageGroupID:         msg.MessageGroupID,
			MessageDeduplicationID: msg.MessageDeduplicationID,
			SequenceNumber:         msg.SequenceNumber,

			MessageSystemAttributes: msg.MessageSystemAttributes,
		}

		dlqMsg.Attributes[systemAttributeDeadLetterQueueSourceArn] = sourceArn

		qd.Messages = append(qd.Messages, dlqMsg)

		qd.broadcastLocked()

		return
	}
}

func parseRedrivePolicy(q *Queue, val string) {
	var rp redrivePolicy
	if err := json.Unmarshal([]byte(val), &rp); err != nil {
		return
	}

	q.DeadLetterTargetArn = rp.DeadLetterTargetArn

	if rp.MaxReceiveCount != "" {
		n, err := rp.MaxReceiveCount.Int64()
		if err != nil {
			return
		}

		q.MaxReceiveCount = int(n)
	}
}
