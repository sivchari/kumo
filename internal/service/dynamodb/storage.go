package dynamodb

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/panics"
	"github.com/sivchari/kumo/internal/service"
	"github.com/sivchari/kumo/internal/storage"
	"github.com/sivchari/kumo/internal/streams"
)

const (
	// snapshotName names the file of the data directory that holds the state.
	snapshotName = "dynamodb"

	defaultRegion   = "us-east-1"
	updateActionAdd = "ADD"
	updateActionDel = "DELETE"
	updateActionRem = "REMOVE"
	updateActionSet = "SET"

	keyTypeHash  = "HASH"
	keyTypeRange = "RANGE"

	errCodeResourceNotFound    = "ResourceNotFoundException"
	errCodeValidation          = "ValidationException"
	errCodeTransactionCanceled = "TransactionCanceledException"

	msgConditionalRequestFailed = "The conditional request failed"
	msgMissingAttribute         = "The provided expression refers to an attribute that does not exist in the item"
	msgKeySchemaMismatch        = "The provided key element does not match the schema"

	// Cancellation reason codes reported in a TransactionCanceledException.
	cancellationReasonNone                   = "None"
	cancellationReasonConditionalCheckFailed = "ConditionalCheckFailed"
	cancellationReasonValidationError        = "ValidationError"

	funcListAppend = "list_append"

	// streamLabelLayout is the time format of a stream's label.
	streamLabelLayout = "2006-01-02T15:04:05.000"
)

// attributeTypeDescriptors lists the DynamoDB type descriptors in the order
// attributeTypeDescriptor probes them.
var attributeTypeDescriptors = []string{"S", "N", "B", "SS", "NS", "BS", "M", "L", typeNull, typeBool}

// The descriptors named in more than one place. NULL is also a legacy
// ComparisonOperator.
const (
	typeNull = "NULL"
	typeBool = "BOOL"
)

// Storage defines the interface for DynamoDB storage operations.
type Storage interface {
	CreateTable(ctx context.Context, req *CreateTableRequest) (*Table, error)
	DeleteTable(ctx context.Context, tableName string) (*Table, error)
	ListTables(ctx context.Context, exclusiveStartTableName string, limit int) ([]string, string, error)
	DescribeTable(ctx context.Context, tableName string) (*Table, error)
	UpdateTable(ctx context.Context, req *UpdateTableRequest) (*Table, error)
	PutItem(ctx context.Context, tableName string, item Item, returnOld bool, cond ConditionInput) (Item, error)
	GetItem(ctx context.Context, tableName string, key Item) (Item, error)
	DeleteItem(ctx context.Context, tableName string, key Item, returnOld bool, cond ConditionInput) (Item, error)
	UpdateItem(ctx context.Context, tableName string, key Item, updateExpr string, exprNames map[string]string, exprValues map[string]AttributeValue, returnValues string, cond ConditionInput) (Item, error)
	Query(ctx context.Context, tableName, indexName string, keyCondExpr string, filterExpr string, exprNames map[string]string, exprValues map[string]AttributeValue, limit int, exclusiveStartKey Item, scanForward bool) ([]Item, Item, int, error)
	Scan(ctx context.Context, tableName string, filterExpr string, exprNames map[string]string, exprValues map[string]AttributeValue, limit int, exclusiveStartKey Item, segment, totalSegments *int) ([]Item, Item, int, error)
	ScanIndex(ctx context.Context, tableName, indexName string, fetches bool, filterExpr string, exprNames map[string]string, exprValues map[string]AttributeValue, limit int, exclusiveStartKey Item, segment, totalSegments *int) ([]Item, Item, int, error)
	TransactWriteItems(ctx context.Context, items []TransactWriteItem) ([]CancellationReason, error)
	TransactGetItems(ctx context.Context, items []TransactGetItem) ([]Item, error)
	BatchWriteItem(ctx context.Context, requestItems map[string][]WriteRequest) (map[string][]WriteRequest, error)
	BatchGetItem(ctx context.Context, requestItems map[string]KeysAndAttributes) (map[string][]Item, error)
	UpdateTimeToLive(ctx context.Context, tableName, attributeName string, enabled bool) error
	DescribeTimeToLive(ctx context.Context, tableName string) (string, bool, error)
	ListTagsOfResource(ctx context.Context, resourceArn string) ([]Tag, error)
	TagResource(ctx context.Context, resourceArn string, tags []Tag) error
	UntagResource(ctx context.Context, resourceArn string, tagKeys []string) error
	DescribeContinuousBackups(ctx context.Context, tableName string) (*ContinuousBackupsDescription, error)
	UpdateContinuousBackups(ctx context.Context, req *UpdateContinuousBackupsRequest) (*ContinuousBackupsDescription, error)
	ExportTableToPointInTime(ctx context.Context, req *ExportTableToPointInTimeRequest) (*ExportDescription, error)
	DescribeExport(ctx context.Context, exportArn string) (*ExportDescription, error)
	ListExports(ctx context.Context, req *ListExportsRequest) ([]ExportSummary, string, error)
	ImportTable(ctx context.Context, req *ImportTableRequest) (*ImportTableDescription, error)
	DescribeImport(ctx context.Context, importArn string) (*ImportTableDescription, error)
	ListImports(ctx context.Context, req *ListImportsRequest) ([]ImportSummary, string, error)
	CreateBackup(ctx context.Context, tableName, backupName string) (*BackupDetails, error)
	DeleteBackup(ctx context.Context, backupArn string) (*BackupDescription, error)
	DescribeBackup(ctx context.Context, backupArn string) (*BackupDescription, error)
	ListBackups(ctx context.Context, req *ListBackupsRequest) ([]BackupSummary, string, error)
	RestoreTableFromBackup(ctx context.Context, req *RestoreTableFromBackupRequest) (*Table, error)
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
	mu     sync.RWMutex          `json:"-"`
	Tables map[string]*tableData `json:"tables"`
	Tags   map[string][]Tag      `json:"tags,omitempty"`
	// Backups outlive the tables they were taken from, so they are kept apart
	// from Tables.
	Backups map[string]*Backup `json:"backups,omitempty"`
	// Exports and Imports are the S3 export and import tasks, keyed by ARN.
	Exports     map[string]*Export `json:"exports,omitempty"`
	Imports     map[string]*Import `json:"imports,omitempty"`
	baseURL     string
	region      string
	dataDir     string
	stopTTL     chan struct{}
	stopOnce    sync.Once
	streamStore *streams.Store
	// objectStore is the S3 access exports and imports use; nil until wired.
	objectStore ObjectStore
	// jobs tracks the exports and imports still running in the background.
	jobs sync.WaitGroup
	// gaveUpJobs says that Drain has failed the jobs still running, which
	// Close then does not wait for.
	gaveUpJobs atomic.Bool
	// dropped holds the saved items the last load did not keep, until they are
	// reported.
	dropped []droppedItem
}

type tableData struct {
	Table *Table  `json:"table"`
	Items itemMap `json:"items"`
}

// NewMemoryStorage creates a new in-memory DynamoDB storage.
func NewMemoryStorage(baseURL string, opts ...Option) *MemoryStorage {
	region := os.Getenv("AWS_DEFAULT_REGION")
	if region == "" {
		region = defaultRegion
	}

	s := &MemoryStorage{
		Tables:      make(map[string]*tableData),
		Tags:        make(map[string][]Tag),
		Backups:     make(map[string]*Backup),
		Exports:     make(map[string]*Export),
		Imports:     make(map[string]*Import),
		baseURL:     baseURL,
		region:      region,
		stopTTL:     make(chan struct{}),
		streamStore: streams.Global,
	}
	for _, o := range opts {
		o(s)
	}

	if s.dataDir != "" {
		if err := storage.Load(s.dataDir, snapshotName, s); err != nil {
			s.abandonSnapshot(err)
		}

		// Before anything can save over the snapshot.
		s.reportDroppedItems()
	}

	go s.ttlReaper()

	return s
}

// abandonSnapshot turns saving off after a snapshot failed to load, so that the
// file is left as it is for repair. storage.Load has already discarded what was
// read before the failure.
func (m *MemoryStorage) abandonSnapshot(err error) {
	slog.Error("dynamodb: starting empty and saving nothing, because the saved state does not load;"+
		" repair or remove the file and restart",
		"dir", m.dataDir, "error", err)

	m.dataDir = ""
}

// ttlReaper periodically scans tables with TTL enabled and deletes expired items.
func (m *MemoryStorage) ttlReaper() {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-m.stopTTL:
			return
		case <-ticker.C:
			m.reapExpiredItems()
		}
	}
}

// reapExpiredItems runs one round of the TTL reaper. A round that panics is
// logged, and the reaper goes on with the next one.
func (m *MemoryStorage) reapExpiredItems() {
	defer panics.Recover("dynamodb: TTL reaper panicked")

	m.deleteExpiredItems()
}

// deleteExpiredItems removes items whose TTL attribute is before the current time.
func (m *MemoryStorage) deleteExpiredItems() {
	m.mu.Lock()
	defer m.mu.Unlock()

	now := time.Now().Unix()
	deleted := false

	for _, td := range m.Tables {
		if !td.Table.TTLEnabled || td.Table.TTLAttributeName == "" {
			continue
		}

		ttlAttr := td.Table.TTLAttributeName

		var keysToDelete []string

		for key, item := range td.Items {
			av, exists := item[ttlAttr]
			if !exists || av.N == nil {
				continue
			}

			ttlVal, err := strconv.ParseInt(*av.N, 10, 64)
			if err != nil {
				continue
			}

			if ttlVal <= now {
				keysToDelete = append(keysToDelete, key)
			}
		}

		for _, key := range keysToDelete {
			item := td.Items[key]
			delete(td.Items, key)
			m.recordChange(td.Table, item, nil, &streams.Identity{PrincipalID: "dynamodb.amazonaws.com", Type: "Service"})

			deleted = true
		}
	}

	if deleted {
		m.saveLocked()
	}
}

// MarshalJSON serializes the storage state to JSON.
func (m *MemoryStorage) MarshalJSON() ([]byte, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	type Alias MemoryStorage

	data, err := json.Marshal(&struct{ *Alias }{Alias: (*Alias)(m)})
	if err != nil {
		return nil, fmt.Errorf("failed to marshal: %w", err)
	}

	return data, nil
}

// UnmarshalJSON restores the storage state from JSON.
func (m *MemoryStorage) UnmarshalJSON(data []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	type Alias MemoryStorage

	aux := &struct{ *Alias }{Alias: (*Alias)(m)}

	if err := json.Unmarshal(data, aux); err != nil {
		return fmt.Errorf("failed to unmarshal: %w", err)
	}

	if m.Tables == nil {
		m.Tables = make(map[string]*tableData)
	}

	if m.Tags == nil {
		m.Tags = make(map[string][]Tag)
	}

	if m.Backups == nil {
		m.Backups = make(map[string]*Backup)
	}

	if m.Exports == nil {
		m.Exports = make(map[string]*Export)
	}

	if m.Imports == nil {
		m.Imports = make(map[string]*Import)
	}

	if err := m.rekeyLoadedItems(); err != nil {
		return err
	}

	m.failInterruptedJobs()
	m.identifyLoadedTables()

	// The record store starts empty, so the tables' streams have to be opened
	// again. The records written before the restart are not kept.
	// A state that is only loaded to be looked at has no store to open them in.
	for _, td := range m.Tables {
		if m.streamStore != nil && td.Table.StreamEnabled && td.Table.LatestStreamArn != "" {
			m.registerStream(td.Table)
		}
	}

	return nil
}

// identifyLoadedTables gives an ID to the tables saved before they had one. It
// follows from the table, so that every start gives the same ID.
func (m *MemoryStorage) identifyLoadedTables() {
	for _, td := range m.Tables {
		if td.Table.TableID != "" {
			continue
		}

		name := td.Table.TableARN + "@" + td.Table.CreationDateTime.UTC().Format(time.RFC3339Nano)
		td.Table.TableID = uuid.NewSHA1(uuid.NameSpaceURL, []byte(name)).String()
	}
}

// saveLocked persists the current state to disk while the caller holds the lock.
func (m *MemoryStorage) saveLocked() {
	if m.dataDir == "" {
		return
	}

	storage.ScheduleSave(m.dataDir, snapshotName, m.MarshalJSON)
}

// Close stops the TTL reaper and saves the storage state to disk if persistence
// is enabled. Exports and imports still running are given service.CloseTimeout,
// as by Drain.
func (m *MemoryStorage) Close() error {
	m.stopOnce.Do(func() { close(m.stopTTL) })

	// Jobs that Drain gave up are saved as failed, whatever they still do.
	if !m.gaveUpJobs.Load() {
		ctx, cancel := context.WithTimeout(context.Background(), service.CloseTimeout)
		defer cancel()

		if err := m.Drain(ctx); err != nil {
			slog.Warn("dynamodb: jobs did not stop in time", "error", err)
		}
	}

	if m.dataDir == "" {
		return nil
	}

	if err := storage.Save(m.dataDir, snapshotName, m); err != nil {
		return fmt.Errorf("failed to save: %w", err)
	}

	return nil
}
