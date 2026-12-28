package sqs

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"sync"

	"github.com/sivchari/kumo/internal/service"
	"github.com/sivchari/kumo/internal/storage"
)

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
