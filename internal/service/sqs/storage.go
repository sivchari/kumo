package sqs

import (
	"cmp"
	"context"
	"crypto/md5" //nolint:gosec // MD5 is required by SQS spec for message body hash
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/service"
	"github.com/sivchari/kumo/internal/storage"
)

// deduplicationInterval is how long SQS remembers a MessageDeduplicationId.
const deduplicationInterval = 5 * time.Minute

// DeduplicationEntry holds deduplication information for FIFO queues.
// It records the message a deduplication ID admitted so that a resend can be
// answered for that message even after it has been received and deleted.
type DeduplicationEntry struct {
	MessageID      string    `json:"messageId"`
	SequenceNumber string    `json:"sequenceNumber"`
	ExpiresAt      time.Time `json:"expiresAt"`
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
	ReceiveMessage(ctx context.Context, queueURL string, maxMessages, visibilityTimeout int, waitTimeSeconds *int, opts ...ReceiveOption) ([]*Message, error)
	DeleteMessage(ctx context.Context, queueURL, receiptHandle string) error
	ChangeMessageVisibility(ctx context.Context, queueURL, receiptHandle string, visibilityTimeout int) error
	PurgeQueue(ctx context.Context, queueURL string) error
	GetQueueAttributes(ctx context.Context, queueURL string, attributeNames []string) (map[string]string, error)
	SetQueueAttributes(ctx context.Context, queueURL string, attributes map[string]string) error
	AddPermission(ctx context.Context, queueURL, label string, awsAccountIDs, actions []string) error
	RemovePermission(ctx context.Context, queueURL, label string) error
	ListDeadLetterSourceQueues(ctx context.Context, queueURL string) ([]string, error)
	StartMessageMoveTask(ctx context.Context, sourceARN, destinationARN string, rate *int) (string, error)
	ListMessageMoveTasks(ctx context.Context, sourceARN string, limit int) ([]MoveTask, error)
	CancelMessageMoveTask(ctx context.Context, handle string) (int, error)
}

// Attribute values for booleans.
const (
	attrValueTrue  = "true"
	attrValueFalse = "false"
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

// Queue name rules; the messages are the ones SQS answers a refused name with.
const (
	maxQueueNameLength  = 80
	fifoQueueNameSuffix = ".fifo"

	messageStandardQueueName = "Can only include alphanumeric characters, hyphens, or underscores. 1 to 80 in length"
	messageFifoQueueName     = "The name of a FIFO queue can only include alphanumeric characters, hyphens, or underscores, must end with .fifo suffix and be 1 to 80 in length."
)

// Bounds SQS accepts for WaitTimeSeconds and ReceiveMessageWaitTimeSeconds.
const (
	minReceiveWaitSeconds = 0
	maxReceiveWaitSeconds = 20
)

// attrPolicy is the GetQueueAttributes/SetQueueAttributes attribute name for
// a queue's access policy document.
const attrPolicy = "Policy"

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

	// moveTasks are the message move tasks, oldest first; movers runs the ones
	// that have a rate.
	moveTasks []*MoveTask
	movers    service.Group
}

// QueueData holds all data associated with a single SQS queue.
type QueueData struct {
	Queue              *Queue                        `json:"queue"`
	Messages           []*Message                    `json:"messages"`
	Inflight           map[string]*Message           `json:"inflight,omitempty"` // receiptHandle -> message
	DeduplicationCache map[string]DeduplicationEntry `json:"dedup,omitempty"`    // deduplicationID -> entry (FIFO only)
	SequenceCounter    uint64                        `json:"sequenceCounter"`    // Per-queue sequence number (FIFO only)
	OrderCounter       uint64                        `json:"orderCounter"`       // Last QueueOrder handed out
	notify             chan struct{}                 // closed when a queue mutation may make a message receivable, see broadcastLocked and watchLocked
	watchers           int                           // the receives waiting for notify
	attempts           map[string]receiveAttempt     // ReceiveRequestAttemptId -> delivery (FIFO only)
}

// enqueueLocked adds a message that joins the queue, behind all it already holds.
// The caller must hold MemoryStorage.mu for writing.
func (qd *QueueData) enqueueLocked(msg *Message) {
	qd.OrderCounter++
	msg.QueueOrder = qd.OrderCounter
	qd.Messages = append(qd.Messages, msg)
}

// compareQueueOrder orders messages as they joined their queue. Messages without
// a QueueOrder fall back to the time they were sent.
func compareQueueOrder(a, b *Message) int {
	return cmp.Or(cmp.Compare(a.QueueOrder, b.QueueOrder), a.SentTimestamp.Compare(b.SentTimestamp))
}

// broadcastLocked wakes every receiver currently long polling on the queue.
// Deleting the queue calls it too, to end those polls, as does a new delay on a
// FIFO queue.
// Call it after a mutation that may make a message receivable: a send, a
// visibility change, a FIFO delete that unlocks a message group, or a move to
// a dead letter queue. It closes the current notify channel, so that the next
// receive to wait makes a fresh one. A closed channel stays closed, so a
// receiver that captured it but has not parked yet still sees the change, and
// every waiter is released. A non-blocking send wakes at most one of them, and
// in that gap is dropped or buffered for only one.
// Time passing is not a mutation; receivers cover it with nextVisibleAt.
// The caller must hold MemoryStorage.mu for writing.
func (qd *QueueData) broadcastLocked() {
	if qd.notify != nil {
		close(qd.notify)
	}

	qd.notify, qd.watchers = nil, 0
}

// watchLocked returns the channel the next broadcastLocked closes, and counts
// the caller as waiting for it until it passes the channel to unwatchLocked.
// The channel is made for those waiting and dropped with the last of them: the
// storage outlives a testing/synctest bubble, and a channel made inside one
// cannot be used outside of it.
// The caller must hold MemoryStorage.mu for writing.
func (qd *QueueData) watchLocked() <-chan struct{} {
	if qd.notify == nil {
		qd.notify = make(chan struct{})
	}

	qd.watchers++

	return qd.notify
}

// unwatchLocked ends a wait for notify, which broadcastLocked may have closed.
// The caller must hold MemoryStorage.mu for writing.
func (qd *QueueData) unwatchLocked(notify <-chan struct{}) {
	if notify == nil || notify != qd.notify {
		return
	}

	qd.watchers--
	if qd.watchers == 0 {
		qd.notify = nil
	}
}

// unwatch is unwatchLocked under the lock. qd may be nil if notify is.
func (s *MemoryStorage) unwatch(qd *QueueData, notify <-chan struct{}) {
	if notify == nil {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	qd.unwatchLocked(notify)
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

		if qd.Queue != nil && qd.Queue.FifoQueue && qd.DeduplicationCache == nil {
			qd.DeduplicationCache = make(map[string]DeduplicationEntry)
		}

		initMessageAttributes(qd.Messages)
		initMessageAttributes(slices.Collect(maps.Values(qd.Inflight)))
	}

	return nil
}

// initMessageAttributes makes the system attributes of loaded messages that
// have none, which delivering a message writes to.
func initMessageAttributes(messages []*Message) {
	for _, message := range messages {
		if message != nil && message.Attributes == nil {
			message.Attributes = make(map[string]string)
		}
	}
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
	s.stopMoveTasks()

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

	// Only the FifoQueue attribute designates a FIFO queue; a name ending in
	// ".fifo" does not, and is refused for a standard queue.
	isFifo := attributes[queueAttrFifoQueue] == attrValueTrue

	if err := validateQueueName(name, isFifo); err != nil {
		return nil, err
	}

	if err := validateQueueAttributes(attributes, true, isFifo); err != nil {
		return nil, err
	}

	if err := validateRedriveDocuments(attributes); err != nil {
		return nil, err
	}

	queueURL := fmt.Sprintf("%s/%s/%s", s.queueBaseURL(), service.AccountID(), name)

	if qd, exists := s.Queues[queueURL]; exists {
		if err := recreateConflict(qd.Queue, attributes, tags); err != nil {
			return nil, err
		}

		return qd.Queue.clone(), nil
	}

	if err := s.validateDeadLetterTarget(attributes[queueAttrRedrivePolicy], queueARN(name), isFifo); err != nil {
		return nil, err
	}

	queue := newQueue(name, queueURL, tags, isFifo, time.Now())

	applyQueueAttributes(queue, attributes)

	if err := validateAttributeCombination(queue); err != nil {
		return nil, err
	}

	qd := &QueueData{
		Queue:    queue,
		Messages: make([]*Message, 0),
		Inflight: make(map[string]*Message),
	}

	if isFifo {
		qd.DeduplicationCache = make(map[string]DeduplicationEntry)
	}

	s.Queues[queueURL] = qd

	s.saveLocked()

	return queue.clone(), nil
}

// newQueue returns a queue carrying the documented default of every attribute.
func newQueue(name, queueURL string, tags map[string]string, isFifo bool, now time.Time) *Queue {
	queue := &Queue{
		Name:                   name,
		URL:                    queueURL,
		ARN:                    queueARN(name),
		Tags:                   maps.Clone(tags),
		CreatedTimestamp:       now,
		LastModifiedTimestamp:  now,
		VisibilityTimeout:      defaultVisibilityTimeout,
		MessageRetentionPeriod: defaultMessageRetentionPeriod,
		MaxMessageSize:         defaultMaximumMessageSize,
		FifoQueue:              isFifo,
	}

	if isFifo {
		queue.DeduplicationScope = deduplicationScopeQueue
		queue.FifoThroughputLimit = throughputLimitPerQueue
	}

	return queue
}

// validateQueueName refuses a name a queue of the requested kind cannot carry. A
// FIFO queue's name must end in ".fifo", a standard queue's name must not, and
// both are 1 to 80 alphanumeric, hyphen or underscore characters before the suffix.
func validateQueueName(name string, fifo bool) error {
	base := name
	suffixed := true

	if fifo {
		suffixed = strings.HasSuffix(name, fifoQueueNameSuffix)
		base = strings.TrimSuffix(name, fifoQueueNameSuffix)
	}

	if suffixed && len(name) <= maxQueueNameLength && base != "" && !strings.ContainsFunc(base, func(r rune) bool { return !isQueueNameCharacter(r) }) {
		return nil
	}

	message := messageStandardQueueName
	if fifo {
		message = messageFifoQueueName
	}

	return &QueueError{Code: errCodeInvalidParameterValue, Message: message}
}

func isQueueNameCharacter(r rune) bool {
	return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-'
}

// DeleteQueue deletes a queue.
func (s *MemoryStorage) DeleteQueue(_ context.Context, queueURL string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	storedURL, qd, err := s.resolveQueueData(queueURL)
	if err != nil {
		return err
	}

	delete(s.Queues, storedURL)
	s.dropMoveTasks(qd.Queue.ARN)

	// Long polls wake to find their queue gone.
	qd.broadcastLocked()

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

	// Name order, which a ListQueues NextToken relies on.
	slices.SortFunc(urls, func(a, b string) int { return strings.Compare(path.Base(a), path.Base(b)) })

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

	return qd.Queue.clone(), nil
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
	SequenceNumber string `json:"sequenceNumber"`
	DedupID        string `json:"dedupId"`

	// Duplicate is the entry of the message the deduplication ID already
	// admitted within the deduplication interval, or nil for a new message.
	Duplicate *DeduplicationEntry `json:"duplicate"`

	// cacheKey is where the message's deduplication ID is remembered.
	cacheKey string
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

	cacheKey := qd.deduplicationKey(messageGroupID, dedupID)

	// SQS keeps tracking a deduplication ID for the whole interval, even after
	// the message it admitted has been received and deleted.
	if entry, exists := qd.DeduplicationCache[cacheKey]; exists {
		return &FifoResult{DedupID: dedupID, Duplicate: &entry}, nil
	}

	qd.SequenceCounter++

	return &FifoResult{
		SequenceNumber: fmt.Sprintf("%d", qd.SequenceCounter),
		DedupID:        dedupID,
		cacheKey:       cacheKey,
	}, nil
}

// deduplicationKey returns the key a deduplication ID is remembered under. With
// DeduplicationScope=messageGroup the same ID in two groups is two IDs, so the
// group is part of the key; at queue scope, the default, the ID alone is.
func (qd *QueueData) deduplicationKey(messageGroupID, dedupID string) string {
	if qd.Queue.DeduplicationScope != deduplicationScopeMessageGroup {
		return dedupID
	}

	// NUL cannot occur in a group ID, so the pair never collides with another.
	return messageGroupID + "\x00" + dedupID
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

// messageCounts splits the queue's messages the way SQS reports them: the ones
// available for retrieval, the ones still waiting out their delay and the ones
// in flight. A received message whose visibility window has ended is available,
// though it stays in Inflight until the next receive.
func (qd *QueueData) messageCounts(now time.Time) (visible, delayed, inflight int) {
	for _, msg := range qd.Messages {
		if msg.VisibleAt.After(now) {
			delayed++

			continue
		}

		visible++
	}

	for _, msg := range qd.Inflight {
		if msg.VisibleAt.After(now) {
			inflight++

			continue
		}

		visible++
	}

	return visible, delayed, inflight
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

// rememberDeduplication records that cacheKey admitted msg, so that a resend
// within the deduplication interval is acknowledged and not delivered.
func (qd *QueueData) rememberDeduplication(cacheKey string, msg *Message, now time.Time) {
	qd.DeduplicationCache[cacheKey] = DeduplicationEntry{
		MessageID:      msg.MessageID,
		SequenceNumber: msg.SequenceNumber,
		ExpiresAt:      now.Add(deduplicationInterval),
	}
}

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

// ReceiveOption configures optional parameters of Storage.ReceiveMessage.
type ReceiveOption func(*receiveOptions)

type receiveOptions struct {
	// visibilityTimeout is the one the receive asks for, nil when it asks for none.
	visibilityTimeout *int

	// attemptID is the ReceiveRequestAttemptId of the call.
	attemptID string

	// polled, when set, holds the queue the receive first found.
	polled **QueueData

	// callerErr, when set, reports why the caller no longer takes messages.
	callerErr func() error
}

// forCaller keeps messages out of flight once ctx is done: nobody is left to
// process them.
func forCaller(ctx context.Context) ReceiveOption {
	return func(o *receiveOptions) { o.callerErr = ctx.Err }
}

// checkCaller returns why the caller no longer takes messages, or nil.
func (o *receiveOptions) checkCaller() error {
	if o.callerErr == nil {
		return nil
	}

	if err := o.callerErr(); err != nil {
		return fmt.Errorf("receive message cancelled: %w", err)
	}

	return nil
}

// pollingQueue ties the receives of one long poll to the queue the first of them
// found, which it records in polled.
func pollingQueue(polled **QueueData) ReceiveOption {
	return func(o *receiveOptions) { o.polled = polled }
}

// stayOn refuses qd when the poll began on another queue: the one it polls has
// been deleted, and qd only took over its URL.
func (o *receiveOptions) stayOn(qd *QueueData) error {
	if o.polled == nil {
		return nil
	}

	if *o.polled == nil {
		*o.polled = qd
	}

	if *o.polled != qd {
		return ErrQueueDoesNotExist
	}

	return nil
}

// newReceiveOptions applies opts. A non-zero visibilityTimeout is a requested
// one too; zero stands for none, which only WithVisibilityTimeout can tell from
// a requested 0.
func newReceiveOptions(visibilityTimeout int, opts []ReceiveOption) receiveOptions {
	var o receiveOptions
	if visibilityTimeout != 0 {
		o.visibilityTimeout = &visibilityTimeout
	}

	for _, opt := range opts {
		opt(&o)
	}

	return o
}

// timeout returns how long the received messages stay hidden: the requested
// visibility timeout when there is one, and the queue's otherwise.
func (o *receiveOptions) timeout(queue *Queue) int {
	if o.visibilityTimeout != nil {
		return *o.visibilityTimeout
	}

	return queue.VisibilityTimeout
}

// WithVisibilityTimeout hides the received messages for seconds instead of the
// queue's VisibilityTimeout, even when it is zero. A nil seconds leaves the
// queue's in force.
func WithVisibilityTimeout(seconds *int) ReceiveOption {
	return func(o *receiveOptions) {
		if seconds != nil {
			o.visibilityTimeout = seconds
		}
	}
}

// ReceiveMessage receives messages from a queue.
// The long-poll duration is waitTimeSeconds when the caller sent one, and the
// queue's ReceiveMessageWaitTimeSeconds when it did not; a duration above zero
// makes the call wait for a message to arrive. Deleting the queue ends the wait
// with ErrQueueDoesNotExist, also when a queue of the same name replaces it.
// A server that stops ends it with no messages.
func (s *MemoryStorage) ReceiveMessage(ctx context.Context, queueURL string, maxMessages, visibilityTimeout int, waitTimeSeconds *int, opts ...ReceiveOption) ([]*Message, error) {
	wait, err := s.receiveWaitTime(queueURL, waitTimeSeconds)
	if err != nil {
		return nil, err
	}

	var polled *QueueData

	opts = append(slices.Clip(opts), pollingQueue(&polled), forCaller(ctx))

	// Try to receive messages immediately.
	result, notify, visibleAt, err := s.receiveMessagesLocked(queueURL, maxMessages, visibilityTimeout, opts...)
	if err != nil {
		return nil, err
	}

	// A closure, to end the wait of whichever look at the queue was the last.
	defer func() { s.unwatch(polled, notify) }()

	if len(result) > 0 || wait <= 0 {
		return result, nil
	}

	// Long polling: wait for messages or timeout.
	timer := time.NewTimer(time.Duration(wait) * time.Second)
	defer timer.Stop()

	waiting, stopWaiting := service.WaitingContext(ctx)
	defer stopWaiting()

	for {
		// A nil channel is never selected, so no message to wait for means no wake-up.
		var visible <-chan time.Time
		if !visibleAt.IsZero() {
			visible = time.After(time.Until(visibleAt))
		}

		select {
		case <-waiting.Done():
			if ctx.Err() != nil {
				return nil, fmt.Errorf("receive message cancelled: %w", ctx.Err())
			}

			// The server is stopping: the caller is answered as if the wait had
			// run out.
			return []*Message{}, nil
		case <-timer.C:
			return []*Message{}, nil
		case <-notify: // a mutation may have made a message receivable
		case <-visible: // a delay or visibility timeout has run out
		}

		// Both inputs are replaced: the woken notify channel is closed and
		// would spin the loop, and visibleAt is now in the past.
		s.unwatch(polled, notify)

		result, notify, visibleAt, err = s.receiveMessagesLocked(queueURL, maxMessages, visibilityTimeout, opts...)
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
// channel, nil when there are messages, and the time the next message becomes
// visible (zero if none will). Both are read under the same lock as the
// delivery, so no change is missed.
func (s *MemoryStorage) receiveMessagesLocked(queueURL string, maxMessages, visibilityTimeout int, opts ...ReceiveOption) ([]*Message, <-chan struct{}, time.Time, error) {
	o := newReceiveOptions(visibilityTimeout, opts)

	s.mu.Lock()
	defer s.mu.Unlock()

	// Asked under the lock, as the caller may leave while this waits for it.
	if err := o.checkCaller(); err != nil {
		return nil, nil, time.Time{}, err
	}

	_, qd, err := s.resolveQueueData(queueURL)
	if err != nil {
		return nil, nil, time.Time{}, err
	}

	if err := o.stayOn(qd); err != nil {
		return nil, nil, time.Time{}, err
	}

	timeout := o.timeout(qd.Queue)
	now := time.Now()

	qd.expireMessages(now)
	s.requeueExpiredMessages(qd, now)

	result := qd.replayAttempt(o.attemptID, now, timeout)
	if result == nil {
		result = s.deliverPending(qd, now, timeout, maxMessages)
		qd.rememberAttempt(o.attemptID, result, now)
	}

	s.saveLocked()

	var notify <-chan struct{}
	if len(result) == 0 {
		notify = qd.watchLocked()
	}

	return result, notify, qd.nextVisibleAt(now), nil
}

// deliverPending delivers up to maxMessages of the queue's messages and returns
// copies of them. Must be called under lock.
func (s *MemoryStorage) deliverPending(qd *QueueData, now time.Time, timeout, maxMessages int) []*Message {
	result := make([]*Message, 0, maxMessages)
	remaining := make([]*Message, 0, len(qd.Messages))

	lockedGroups := qd.lockedMessageGroups()

	// A queue that is its own dead letter queue gets messages back while the
	// loop runs, so they are collected apart from the ones it reads.
	pending := qd.Messages
	qd.Messages = nil

	for _, msg := range pending {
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

		if s.deliverMessage(qd, msg, now, timeout) {
			result = append(result, msg.clone())
		}
	}

	qd.Messages = append(remaining, qd.Messages...)

	return result
}

// deliverMessage makes a message invisible and adds it to inflight.
// Returns true if delivered, false if moved to DLQ. Must be called under lock.
func (s *MemoryStorage) deliverMessage(qd *QueueData, msg *Message, now time.Time, visibilityTimeout int) bool {
	msg.ReceiptHandle = newReceiptHandle(qd.Queue.Name, msg.MessageID)
	msg.VisibleAt = now.Add(time.Duration(visibilityTimeout) * time.Second)
	msg.ReceiveCount++
	msg.Attributes["ApproximateReceiveCount"] = fmt.Sprintf("%d", msg.ReceiveCount)

	if msg.Attributes["ApproximateFirstReceiveTimestamp"] == "" {
		msg.Attributes["ApproximateFirstReceiveTimestamp"] = fmt.Sprintf("%d", now.UnixMilli())
	}

	if qd.Queue.MaxReceiveCount > 0 && msg.ReceiveCount > qd.Queue.MaxReceiveCount &&
		s.moveToDeadLetterQueue(qd.Queue.ARN, qd.Queue.DeadLetterTargetArn, msg) {
		return false
	}

	qd.Inflight[msg.ReceiptHandle] = msg

	return true
}

// ChangeMessageVisibility changes the visibility timeout of an inflight message.
func (s *MemoryStorage) ChangeMessageVisibility(_ context.Context, queueURL, receiptHandle string, visibilityTimeout int) error {
	if visibilityTimeout < 0 || visibilityTimeout > maxVisibilityTimeout {
		return outOfRangeError("VisibilityTimeout", visibilityTimeout, reasonChangedVisibilityRange)
	}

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

	if _, exists := qd.Inflight[receiptHandle]; exists {
		delete(qd.Inflight, receiptHandle)
	} else if err := qd.deleteByEarlierHandle(receiptHandle); err != nil {
		return err
	}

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
	s.mu.Lock()
	defer s.mu.Unlock()

	_, qd, err := s.resolveQueueData(queueURL)
	if err != nil {
		return nil, err
	}

	if err := validateAttributeNames(attributeNames); err != nil {
		return nil, err
	}

	now := time.Now()

	// Expired messages are not counted.
	if qd.expireMessages(now) {
		s.saveLocked()
	}

	visible, delayed, inflight := qd.messageCounts(now)

	allAttrs := qd.Queue.configuredAttributes()
	allAttrs[queueAttrApproximateNumberOfMessages] = strconv.Itoa(visible)
	allAttrs[queueAttrApproximateMessagesDelayed] = strconv.Itoa(delayed)
	allAttrs[queueAttrApproximateMessagesNotVisible] = strconv.Itoa(inflight)

	if slices.Contains(attributeNames, queueAttrAll) {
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

	if err := validateQueueAttributes(attributes, false, qd.Queue.FifoQueue); err != nil {
		return err
	}

	if err := validateRedriveDocuments(attributes); err != nil {
		return err
	}

	if err := s.validateDeadLetterTarget(attributes[queueAttrRedrivePolicy], qd.Queue.ARN, qd.Queue.FifoQueue); err != nil {
		return err
	}

	// The call is applied to a copy so a combination SQS refuses leaves the
	// queue untouched.
	updated := *qd.Queue

	applyQueueAttributes(&updated, attributes)

	if err := validateAttributeCombination(&updated); err != nil {
		return err
	}

	updated.LastModifiedTimestamp = time.Now()
	delayChanged := updated.DelaySeconds != qd.Queue.DelaySeconds
	*qd.Queue = updated

	// The queue delay is retroactive on a FIFO queue only.
	if updated.FifoQueue && delayChanged {
		qd.redelayLocked()
	}

	s.saveLocked()

	return nil
}

// redelayLocked applies the queue's DelaySeconds to the messages it holds that
// have not been received yet, counting from when each joined it: when it was
// sent, or when it was moved there as to a dead letter queue. The caller must
// hold MemoryStorage.mu for writing.
func (qd *QueueData) redelayLocked() {
	delay := time.Duration(qd.Queue.DelaySeconds) * time.Second

	for _, msg := range qd.Messages {
		if msg.ReceiveCount != 0 {
			continue
		}

		enqueued := msg.SentTimestamp
		if !msg.MovedAt.IsZero() {
			enqueued = msg.MovedAt
		}

		msg.VisibleAt = enqueued.Add(delay)
	}

	qd.broadcastLocked()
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

// requeueExpiredMessages moves inflight messages whose visibility timeout has
// expired back to their place in the message queue, so a redelivery keeps the
// order the messages joined in. If the queue has a DLQ configured and the
// message's ReceiveCount has reached MaxReceiveCount, the message is moved to the
// DLQ instead, or stays in this queue if the DLQ is gone. Must be called under
// lock.
func (s *MemoryStorage) requeueExpiredMessages(qd *QueueData, now time.Time) {
	var expired []*Message

	for handle, msg := range qd.Inflight {
		if msg.VisibleAt.After(now) {
			continue
		}

		delete(qd.Inflight, handle)

		expired = append(expired, msg)
	}

	if len(expired) == 0 {
		return
	}

	// Map iteration is unordered, and the order also decides how messages line
	// up in the DLQ.
	slices.SortFunc(expired, compareQueueOrder)

	for _, msg := range expired {
		// Check DLQ redrive policy: if the message has already been received
		// MaxReceiveCount times, move it to the DLQ.
		if qd.Queue.MaxReceiveCount > 0 && msg.ReceiveCount >= qd.Queue.MaxReceiveCount &&
			s.moveToDeadLetterQueue(qd.Queue.ARN, qd.Queue.DeadLetterTargetArn, msg) {
			continue
		}

		qd.Messages = append(qd.Messages, msg)
	}

	slices.SortStableFunc(qd.Messages, compareQueueOrder)
}

// moveToDeadLetterQueue moves a message from the queue identified by sourceArn
// to the dead letter queue, and reports whether there was one to take it. Must
// be called under lock.
func (s *MemoryStorage) moveToDeadLetterQueue(sourceArn, dlqArn string, msg *Message) bool {
	for _, qd := range s.Queues {
		if qd.Queue.ARN != dlqArn {
			continue
		}

		now := time.Now()
		dlqMsg := &Message{
			MessageID:              msg.MessageID,
			Body:                   msg.Body,
			MD5OfBody:              msg.MD5OfBody,
			Attributes:             maps.Clone(msg.Attributes),
			MessageAttributes:      msg.MessageAttributes,
			SentTimestamp:          msg.SentTimestamp,
			VisibleAt:              now,
			MovedAt:                now,
			ReceiveCount:           0,
			MessageGroupID:         msg.MessageGroupID,
			MessageDeduplicationID: msg.MessageDeduplicationID,
			SequenceNumber:         msg.SequenceNumber,

			MessageSystemAttributes: msg.MessageSystemAttributes,
		}

		dlqMsg.Attributes[systemAttributeDeadLetterQueueSourceArn] = sourceArn

		qd.enqueueLocked(dlqMsg)

		qd.broadcastLocked()

		return true
	}

	return false
}
