package dynamodb

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"log/slog"
	"math/big"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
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

// CreateTable creates a new table.
func (m *MemoryStorage) CreateTable(_ context.Context, req *CreateTableRequest) (*Table, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, err := m.createTableLocked(req); err != nil {
		return nil, err
	}

	return tableCopy(m.Tables[req.TableName]), nil
}

// tableCopy returns a copy of the table, with its item count, that a caller can
// read after m.mu is released.
func tableCopy(td *tableData) *Table {
	table := cloneTable(td.Table)
	table.ItemCount = int64(len(td.Items))

	return table
}

// createTableLocked creates a table while the caller holds the write lock and
// returns the stored table itself.
func (m *MemoryStorage) createTableLocked(req *CreateTableRequest) (*Table, error) {
	if err := checkIndexCounts(req); err != nil {
		return nil, err
	}

	if err := checkKeyDefinitions(req); err != nil {
		return nil, err
	}

	if _, exists := m.Tables[req.TableName]; exists {
		return nil, &TableError{
			Code:    "ResourceInUseException",
			Message: fmt.Sprintf("Table already exists: %s", req.TableName),
		}
	}

	billingMode := req.BillingMode
	if billingMode == "" {
		billingMode = "PROVISIONED"
	}

	tableClass := cmp.Or(req.TableClass, defaultTableClass)

	now := time.Now()

	table := &Table{
		Name:                   req.TableName,
		TableID:                uuid.NewString(),
		KeySchema:              req.KeySchema,
		AttributeDefinitions:   req.AttributeDefinitions,
		ProvisionedThroughput:  req.ProvisionedThroughput,
		GlobalSecondaryIndexes: req.GlobalSecondaryIndexes,
		LocalSecondaryIndexes:  req.LocalSecondaryIndexes,
		CreationDateTime:       now,
		TableStatus:            statusActive,
		ItemCount:              0,
		TableSizeBytes:         0,
		TableARN:               fmt.Sprintf("arn:aws:dynamodb:%s:%s:table/%s", m.region, service.AccountID(), req.TableName),
		BillingMode:            billingMode,
		DeletionProtection:     req.DeletionProtectionEnabled,
		TableClass:             tableClass,
		TableClassUpdatedAt:    now,
		WarmThroughput:         warmThroughputForCreate(req.WarmThroughput),
	}

	m.setupTableStream(table, req)

	m.Tables[req.TableName] = &tableData{
		Table: table,
		Items: make(map[string]Item),
	}

	if len(req.Tags) > 0 {
		m.Tags[table.TableARN] = req.Tags
	}

	m.saveLocked()

	return table, nil
}

// setupTableStream enables streams on the table and registers it in the shared
// event store, when the request asks for streaming.
func (m *MemoryStorage) setupTableStream(table *Table, req *CreateTableRequest) {
	if req.StreamSpecification == nil || !req.StreamSpecification.StreamEnabled {
		return
	}

	m.enableStream(table, req.StreamSpecification.StreamViewType)
}

// enableStream opens a new stream on the table.
func (m *MemoryStorage) enableStream(table *Table, viewType string) {
	at := time.Now().UTC()

	// A stream disabled within the same millisecond has this label already.
	arn := table.TableARN + "/stream/" + at.Format(streamLabelLayout)
	for arn == table.LatestStreamArn {
		at = at.Add(time.Millisecond)
		arn = table.TableARN + "/stream/" + at.Format(streamLabelLayout)
	}

	table.StreamEnabled = true
	table.StreamViewType = viewType
	table.LatestStreamArn = arn

	m.registerStream(table)
}

// streamLabel returns the label a stream ARN ends with, or "" for no ARN.
func streamLabel(streamARN string) string {
	return streamARN[strings.LastIndex(streamARN, "/")+1:]
}

// checkStreamChange refuses a StreamSpecification that UpdateTable cannot apply
// to the table.
func checkStreamChange(table *Table, spec *StreamSpecification) error {
	switch {
	case spec == nil:
		return nil
	case !spec.StreamEnabled:
		if !table.StreamEnabled {
			return newValidationException("Table has no stream to disable: TableName: " + table.Name)
		}

		return nil
	case table.StreamEnabled:
		return newValidationException("Table already has an enabled stream: TableName: " + table.Name)
	}

	switch spec.StreamViewType {
	case "KEYS_ONLY", "NEW_IMAGE", "OLD_IMAGE", "NEW_AND_OLD_IMAGES":
		return nil
	case "":
		return newValidationException(invalidParametersPrefix + "If stream is being enabled then UpdateViewType is required")
	default:
		return newValidationException(fmt.Sprintf(validationErrorPrefix+
			"Value '%s' at 'streamSpecification.streamViewType' failed to satisfy constraint: "+
			"Member must satisfy enum value set: [NEW_IMAGE, OLD_IMAGE, NEW_AND_OLD_IMAGES, KEYS_ONLY]",
			spec.StreamViewType))
	}
}

// changeStream turns the table's stream on or off, as a spec that
// checkStreamChange accepted asks.
func (m *MemoryStorage) changeStream(table *Table, spec *StreamSpecification) {
	switch {
	case spec == nil:
	case spec.StreamEnabled:
		m.enableStream(table, spec.StreamViewType)
	default:
		// The table keeps the ARN: the disabled stream stays readable under it.
		m.streamStore.DisableStream(table.LatestStreamArn)
		table.StreamEnabled = false
		table.StreamViewType = ""
	}
}

// registerStream opens the stream of a table that has one to readers.
func (m *MemoryStorage) registerStream(table *Table) {
	label := streamLabel(table.LatestStreamArn)

	created, err := time.Parse(streamLabelLayout, label)
	if err != nil {
		created = table.CreationDateTime
	}

	keySchema := make([]streams.KeySchemaElement, len(table.KeySchema))
	for i, ks := range table.KeySchema {
		keySchema[i] = streams.KeySchemaElement{
			AttributeName: ks.AttributeName,
			KeyType:       ks.KeyType,
		}
	}

	m.streamStore.RegisterStream(&streams.StreamInfo{
		StreamARN:      table.LatestStreamArn,
		TableName:      table.Name,
		StreamViewType: table.StreamViewType,
		StreamLabel:    label,
		StreamStatus:   streams.StreamStatusEnabled,
		KeySchema:      keySchema,
		CreationTime:   created,
	})
}

// DeleteTable deletes a table and its tags.
//
// A table that is still being created, which in kumo means one an import is
// filling, is refused with ResourceInUseException, and one under deletion
// protection with ValidationException.
func (m *MemoryStorage) DeleteTable(_ context.Context, tableName string) (*Table, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	td, exists := m.Tables[tableName]
	if !exists {
		return nil, &TableError{
			Code:    errCodeResourceNotFound,
			Message: fmt.Sprintf("Requested resource not found: Table: %s not found", tableName),
		}
	}

	table := td.Table
	if table.TableStatus == statusCreating {
		return nil, &TableError{
			Code:    errCodeResourceInUse,
			Message: "Attempt to change a resource which is still in use: Table is being created: " + tableName,
		}
	}

	if table.DeletionProtection {
		return nil, newValidationException("Resource cannot be deleted as it is currently protected against deletion. " +
			"Disable deletion protection first.")
	}

	table.TableStatus = "DELETING"

	if table.StreamEnabled {
		m.streamStore.DisableStream(table.LatestStreamArn)
	}

	deleted := tableCopy(td)

	delete(m.Tables, tableName)
	// The ARN is derived from the name, so a later table of the same name would
	// otherwise inherit these tags.
	delete(m.Tags, table.TableARN)

	m.saveLocked()

	return deleted, nil
}

// ListTables lists all tables.
func (m *MemoryStorage) ListTables(_ context.Context, exclusiveStartTableName string, limit int) ([]string, string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	// The documented maximum Limit, which is also the default.
	const maxListTables = 100

	if limit <= 0 || limit > maxListTables {
		limit = maxListTables
	}

	names := make([]string, 0, len(m.Tables))
	for name := range m.Tables {
		names = append(names, name)
	}

	sort.Strings(names)

	// The start name is a position in the order: it need not name a table, and
	// nothing may follow it.
	startIdx, found := slices.BinarySearch(names, exclusiveStartTableName)
	if found {
		startIdx++
	}

	endIdx := startIdx + limit
	if endIdx > len(names) {
		endIdx = len(names)
	}

	result := names[startIdx:endIdx]

	var lastEvaluated string
	if endIdx < len(names) {
		lastEvaluated = result[len(result)-1]
	}

	return result, lastEvaluated, nil
}

// DescribeTable describes a table.
func (m *MemoryStorage) DescribeTable(_ context.Context, tableName string) (*Table, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	td, exists := m.Tables[tableName]
	if !exists {
		return nil, &TableError{
			Code:    errCodeResourceNotFound,
			Message: fmt.Sprintf("Requested resource not found: Table: %s not found", tableName),
		}
	}

	return tableCopy(td), nil
}

// UpdateTable applies UpdateTable request changes to a table.
func (m *MemoryStorage) UpdateTable(_ context.Context, req *UpdateTableRequest) (*Table, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	td, exists := m.Tables[req.TableName]
	if !exists {
		return nil, &TableError{
			Code:    errCodeResourceNotFound,
			Message: fmt.Sprintf("Requested resource not found: Table: %s not found", req.TableName),
		}
	}

	// Ahead of every change, so that a refused one leaves the table as it was.
	if err := checkStreamChange(td.Table, req.StreamSpecification); err != nil {
		return nil, err
	}

	if req.BillingMode != "" || req.ProvisionedThroughput != nil || len(req.GlobalSecondaryIndexUpdates) > 0 {
		// A new Table, so that a reader holding the old one is not raced. It
		// comes first: a refused change leaves the whole table as it was.
		updated, err := updatedCapacityAndIndexes(td.Table, req)
		if err != nil {
			return nil, err
		}

		td.Table = updated
	}

	if req.TableClass != "" && req.TableClass != td.Table.TableClass {
		td.Table.TableClass = req.TableClass
		td.Table.TableClassUpdatedAt = time.Now()
	}

	if req.DeletionProtectionEnabled != nil {
		td.Table.DeletionProtection = *req.DeletionProtectionEnabled
	}

	m.changeStream(td.Table, req.StreamSpecification)

	td.Table.ItemCount = int64(len(td.Items))

	m.saveLocked()

	return tableCopy(td), nil
}

// PutItem puts an item into a table.
func (m *MemoryStorage) PutItem(_ context.Context, tableName string, item Item, returnOld bool, cond ConditionInput) (Item, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	td, exists := m.Tables[tableName]
	if !exists {
		return nil, &TableError{
			Code:    errCodeResourceNotFound,
			Message: fmt.Sprintf("Requested resource not found: Table: %s not found", tableName),
		}
	}

	// PutItem names a table key of another type; a batch and an import answer as
	// for any key that does not fit the schema.
	if mismatch := tableKeyTypeMismatch(td.Table, item); mismatch != "" {
		return nil, newValidationException(mismatch)
	}

	if err := validateItemKey(td.Table, item); err != nil {
		return nil, err
	}

	if err := checkItemSize(item); err != nil {
		return nil, err
	}

	key := m.serializeKey(td.Table, item)

	var existingItem Item
	if existing, ok := td.Items[key]; ok {
		existingItem = existing
	}

	if err := checkWriteCondition(existingItem, cond); err != nil {
		return m.conditionCheckFailedItem(existingItem, cond, err), err
	}

	var oldItem Item

	if returnOld && existingItem != nil {
		oldItem = m.copyItem(existingItem)
	}

	td.Items[key] = m.copyItem(item)
	m.recordChange(td.Table, existingItem, item, nil)
	m.saveLocked()

	return oldItem, nil
}

// GetItem gets an item from a table.
func (m *MemoryStorage) GetItem(_ context.Context, tableName string, key Item) (Item, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	td, exists := m.Tables[tableName]
	if !exists {
		return nil, &TableError{
			Code:    errCodeResourceNotFound,
			Message: fmt.Sprintf("Requested resource not found: Table: %s not found", tableName),
		}
	}

	if err := validateKey(td.Table, key); err != nil {
		return nil, err
	}

	keyStr := m.serializeKey(td.Table, key)
	if item, ok := td.Items[keyStr]; ok {
		return m.copyItem(item), nil
	}

	//nolint:nilnil // DynamoDB returns nil item when key not found (valid behavior).
	return nil, nil
}

// DeleteItem deletes an item from a table.
func (m *MemoryStorage) DeleteItem(_ context.Context, tableName string, key Item, returnOld bool, cond ConditionInput) (Item, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	td, exists := m.Tables[tableName]
	if !exists {
		return nil, &TableError{
			Code:    errCodeResourceNotFound,
			Message: fmt.Sprintf("Requested resource not found: Table: %s not found", tableName),
		}
	}

	if err := validateKey(td.Table, key); err != nil {
		return nil, err
	}

	keyStr := m.serializeKey(td.Table, key)

	var existingItem Item
	if existing, ok := td.Items[keyStr]; ok {
		existingItem = existing
	}

	if err := checkWriteCondition(existingItem, cond); err != nil {
		return m.conditionCheckFailedItem(existingItem, cond, err), err
	}

	var oldItem Item

	if existingItem != nil {
		if returnOld {
			oldItem = m.copyItem(existingItem)
		}

		delete(td.Items, keyStr)
		m.recordChange(td.Table, existingItem, nil, nil)
	}

	m.saveLocked()

	return oldItem, nil
}

// UpdateItem updates an item in a table.
func (m *MemoryStorage) UpdateItem(_ context.Context, tableName string, key Item, updateExpr string, exprNames map[string]string, exprValues map[string]AttributeValue, returnValues string, cond ConditionInput) (Item, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	td, exists := m.Tables[tableName]
	if !exists {
		return nil, &TableError{
			Code:    errCodeResourceNotFound,
			Message: fmt.Sprintf("Requested resource not found: Table: %s not found", tableName),
		}
	}

	if err := validateUpdateRequest(td.Table, key, updateExpr); err != nil {
		return nil, err
	}

	// A type that the request alone decides refuses it before the item is read.
	if err := checkValueOperandTypes(updateExpr, exprNames, exprValues); err != nil {
		return nil, err
	}

	keyStr := m.serializeKey(td.Table, key)
	item, itemExists := td.Items[keyStr]

	// A missing item is nil here, which is what the condition sees.
	if err := checkWriteCondition(item, cond); err != nil {
		return m.conditionCheckFailedItem(item, cond, err), err
	}

	var oldItem Item

	switch {
	case itemExists:
		oldItem = m.copyItem(item)
	case cond.KeepMissing:
		// Nothing is stored, but a key attribute still cannot be updated.
		return Item{}, validateUpdateExpressionDoesNotTouchKeys(updateExpr, exprNames, td.Table.KeySchema)
	default:
		item = m.copyItem(key)
	}

	if updateExpr != "" {
		updated, err := m.applyValidatedUpdateExpression(td.Table, item, updateExpr, exprNames, exprValues)
		if err != nil {
			return nil, err
		}

		item = updated
	}

	if itemSize(item) > maxItemSize {
		return nil, newValidationException(msgUpdatedItemTooLarge)
	}

	td.Items[keyStr] = item
	m.recordChange(td.Table, oldItem, item, nil)
	m.saveLocked()

	return m.updateResult(returnValues, oldItem, item, updateExpr, exprNames), nil
}

// validateUpdateRequest validates the key and checks the update expression
// syntax, so a malformed expression is rejected before the condition is
// evaluated.
func validateUpdateRequest(table *Table, key Item, updateExpr string) error {
	if err := validateKey(table, key); err != nil {
		return err
	}

	if updateExpr == "" {
		return nil
	}

	_, err := parseUpdateClauses(updateExpr)

	return err
}

// checkWriteCondition evaluates a write's ConditionExpression against the
// existing item (nil for a new item), returning a ValidationException for an
// unparseable expression, a ConditionalCheckFailedException when it evaluates
// false, or nil when it passes.
func checkWriteCondition(condItem Item, cond ConditionInput) error {
	ok, err := evaluateCondition(condItem, cond)
	if err != nil {
		return &TableError{
			Code:    errCodeValidation,
			Message: conditionExpressionPrefix + err.Error(),
		}
	}

	if !ok {
		return &TableError{
			Code:    ErrCodeConditionalCheckFailed,
			Message: msgConditionalRequestFailed,
		}
	}

	return nil
}

// conditionCheckFailedItem returns the item to report with a
// ConditionalCheckFailedException from checkWriteCondition: a copy of the
// existing item when the write set ReturnValuesOnConditionCheckFailure to
// ALL_OLD, nil otherwise.
func (m *MemoryStorage) conditionCheckFailedItem(existingItem Item, cond ConditionInput, err error) Item {
	var tErr *TableError
	if !errors.As(err, &tErr) || tErr.Code != ErrCodeConditionalCheckFailed ||
		cond.ReturnValuesOnConditionCheckFailure != ReturnValuesOnConditionCheckFailureAllOld {
		return nil
	}

	return m.copyItem(existingItem)
}

// resolveKeySchema returns the key schema for the given index name.
// If indexName is empty, the table's key schema is returned.
// It searches both GSIs and LSIs.
func resolveKeySchema(table *Table, indexName string) ([]KeySchemaElement, error) {
	if indexName == "" {
		return table.KeySchema, nil
	}

	for _, gsi := range table.GlobalSecondaryIndexes {
		if gsi.IndexName == indexName {
			return gsi.KeySchema, nil
		}
	}

	for _, lsi := range table.LocalSecondaryIndexes {
		if lsi.IndexName == indexName {
			return lsi.KeySchema, nil
		}
	}

	return nil, &TableError{
		Code:    errCodeValidation,
		Message: fmt.Sprintf("The table does not have the specified index: %s", indexName),
	}
}

// Query queries items from a table.
func (m *MemoryStorage) Query(_ context.Context, tableName, indexName, keyCondExpr, filterExpr string, exprNames map[string]string, exprValues map[string]AttributeValue, limit int, exclusiveStartKey Item, scanForward bool) ([]Item, Item, int, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	td, exists := m.Tables[tableName]
	if !exists {
		return nil, nil, 0, &TableError{
			Code:    errCodeResourceNotFound,
			Message: fmt.Sprintf("Requested resource not found: Table: %s not found", tableName),
		}
	}

	keySchema, err := resolveKeySchema(td.Table, indexName)
	if err != nil {
		return nil, nil, 0, err
	}

	partitionKeyName := keyAttrName(keySchema, keyTypeHash)
	partitionKeyValue := m.extractPartitionKeyValue(keyCondExpr, partitionKeyName, exprNames, exprValues)

	keyCond := ConditionInput{Expression: keyCondExpr, ExprNames: exprNames, ExprValues: exprValues}

	// Validate expressions up front so unparseable ones are rejected even when no
	// item is evaluated (empty table or no key match).
	if keyCondExpr != "" {
		if _, err := evaluateCondition(Item{}, keyCond); err != nil {
			return nil, nil, 0, invalidKeyConditionExpression(err)
		}
	}

	if err := m.validateFilterExpression(filterExpr, exprNames, exprValues); err != nil {
		return nil, nil, 0, err
	}

	candidates, err := m.queryMatchingItems(td.Items, partitionKeyName, partitionKeyValue, keyCond)
	if err != nil {
		return nil, nil, 0, err
	}

	if indexName != "" {
		candidates = itemsInIndex(td.Table, keySchema, candidates)
	}

	pageKeyNames := keyNames(keySchema, td.Table.KeySchema)
	if err := validateStartKey(td.Table, exclusiveStartKey, pageKeyNames); err != nil {
		return nil, nil, 0, err
	}

	if err := m.validateStartKeyPartition(exclusiveStartKey, partitionKeyName, partitionKeyValue); err != nil {
		return nil, nil, 0, err
	}

	page := orderAfterStartKey(candidates, pageKeyNames, exclusiveStartKey, scanForward)

	items, lastKey, scannedCount, err := m.evaluatePage(pageKeyNames, page, filterExpr, exprNames, exprValues, limit, readSize(td.Table, indexName))
	if err != nil {
		return nil, nil, 0, err
	}

	return items, lastKey, scannedCount, nil
}

// keyAttrName returns the attribute name of the key schema element with the
// given key type (keyTypeHash or keyTypeRange), or "" if absent.
func keyAttrName(keySchema []KeySchemaElement, keyType string) string {
	for _, ks := range keySchema {
		if ks.KeyType == keyType {
			return ks.AttributeName
		}
	}

	return ""
}

// matchesPartitionKey reports whether the item's partition key equals the
// queried value. A nil value (no partition key in the condition) matches all.
func (m *MemoryStorage) matchesPartitionKey(item Item, partitionKeyName string, partitionKeyValue *AttributeValue) bool {
	if partitionKeyValue == nil {
		return true
	}

	itemVal, ok := item[partitionKeyName]
	if !ok {
		return false
	}

	return compareAttributeValues(itemVal, *partitionKeyValue, "=")
}

// queryMatchingItems walks the table's items and returns those that match the
// partition key and the full key condition, in table order. Filtering and
// Limit are applied afterward, once the candidates are sorted by sort key and
// positioned past ExclusiveStartKey, so that Limit bounds evaluated items
// rather than post-filter matches (see evaluatePage).
func (m *MemoryStorage) queryMatchingItems(items map[string]Item, partitionKeyName string, partitionKeyValue *AttributeValue, keyCond ConditionInput) ([]Item, error) {
	var candidates []Item

	for _, item := range items {
		if !m.matchesPartitionKey(item, partitionKeyName, partitionKeyValue) {
			continue
		}

		// Full key condition covers RANGE conditions like >=, BETWEEN, begins_with.
		if keyCond.Expression != "" {
			ok, err := evaluateCondition(item, keyCond)
			if err != nil {
				return nil, invalidKeyConditionExpression(err)
			}

			if !ok {
				continue
			}
		}

		candidates = append(candidates, item)
	}

	return candidates, nil
}

// itemsInIndex returns the items that an index with the given key schema holds:
// those with every attribute of the key, each of its declared type and not
// empty. It reuses the space of items.
//
// CreateTable does not require the key attributes of an index to be defined, so
// an attribute without a definition may have any type.
func itemsInIndex(table *Table, indexKeys []KeySchemaElement, items []Item) []Item {
	attrTypes := keyAttributeTypes(table)

	return slices.DeleteFunc(items, func(item Item) bool {
		return slices.ContainsFunc(indexKeys, func(key KeySchemaElement) bool {
			av, ok := item[key.AttributeName]
			attrType := attrTypes[key.AttributeName]

			return !ok || emptyValueKind(&av) != "" || (attrType != "" && !matchesKeyAttributeType(av, attrType))
		})
	})
}

// keyNames returns the attribute names of the given key schemas, each
// schema's HASH key before its RANGE key, without duplicates. For an index
// query that is the index key followed by the table key, which is both the
// order of the results and the attributes of LastEvaluatedKey.
func keyNames(schemas ...[]KeySchemaElement) []string {
	var names []string

	for _, schema := range schemas {
		for _, keyType := range []string{keyTypeHash, keyTypeRange} {
			if name := keyAttrName(schema, keyType); name != "" && !slices.Contains(names, name) {
				names = append(names, name)
			}
		}
	}

	return names
}

// validateStartKey rejects an ExclusiveStartKey that is not exactly a key of
// the table or index being read: it must hold every attribute in names, each
// of the declared type, and nothing else.
func validateStartKey(table *Table, exclusiveStartKey Item, names []string) error {
	if exclusiveStartKey == nil {
		return nil
	}

	if len(exclusiveStartKey) != len(names) {
		return newInvalidStartKeyException()
	}

	attrTypes := keyAttributeTypes(table)

	for _, name := range names {
		av, ok := exclusiveStartKey[name]
		if !ok {
			return newInvalidStartKeyException()
		}

		if attrType, defined := attrTypes[name]; defined && !matchesKeyAttributeType(av, attrType) {
			return newInvalidStartKeyException()
		}
	}

	return nil
}

func newInvalidStartKeyException() *TableError {
	return newValidationException("The provided starting key is invalid: The provided key element does not match the schema")
}

// validateStartKeyPartition rejects an ExclusiveStartKey of a Query whose
// partition key differs from the queried one, since it could not have been
// returned as a LastEvaluatedKey of that Query. A nil partitionKeyValue
// (no partition key in the condition) accepts any start key.
func (m *MemoryStorage) validateStartKeyPartition(exclusiveStartKey Item, partitionKeyName string, partitionKeyValue *AttributeValue) error {
	if exclusiveStartKey == nil || m.matchesPartitionKey(exclusiveStartKey, partitionKeyName, partitionKeyValue) {
		return nil
	}

	return newValidationException("The provided starting key is outside query boundaries based on provided conditions")
}

// orderAfterStartKey sorts items in place by the attributes in names,
// descending when forward is false, and returns the items positioned after
// exclusiveStartKey. The start key's item need not still exist, so a page
// boundary item deleted between calls neither repeats nor skips items.
func orderAfterStartKey(items []Item, names []string, exclusiveStartKey Item, forward bool) []Item {
	direction := 1
	if !forward {
		direction = -1
	}

	slices.SortFunc(items, func(a, b Item) int {
		return direction * compareKeys(names, a, b)
	})

	if exclusiveStartKey == nil {
		return items
	}

	start := sort.Search(len(items), func(i int) bool {
		return direction*compareKeys(names, items[i], exclusiveStartKey) > 0
	})

	return items[start:]
}

// compareKeys orders a and b by the attributes in names, in turn. An item
// missing an attribute sorts before one that has it.
func compareKeys(names []string, a, b Item) int {
	for _, name := range names {
		va, okA := a[name]
		vb, okB := b[name]

		if okA != okB {
			if okA {
				return 1
			}

			return -1
		}

		if !okA {
			continue
		}

		if c := compareKeyValues(&va, &vb); c != 0 {
			return c
		}
	}

	return 0
}

// compareKeyValues orders key attribute values as DynamoDB does: numbers by
// exact value, strings and binary byte by byte.
func compareKeyValues(a, b *AttributeValue) int {
	switch {
	case a.N != nil && b.N != nil:
		x, okA := parseNumber(*a.N)
		y, okB := parseNumber(*b.N)

		if okA && okB {
			return x.Cmp(y)
		}

		return strings.Compare(*a.N, *b.N)
	case a.S != nil && b.S != nil:
		return strings.Compare(*a.S, *b.S)
	case a.B != nil && b.B != nil:
		return bytes.Compare(a.B, b.B)
	default:
		return cmp.Compare(keyTypeRank(a), keyTypeRank(b))
	}
}

// keyTypeRank gives mismatched key types, which only a malformed start key
// can produce, a fixed order.
func keyTypeRank(av *AttributeValue) int {
	switch {
	case av.S != nil:
		return 1
	case av.N != nil:
		return 2
	case av.B != nil:
		return 3
	default:
		return 0
	}
}

// evaluatePage evaluates candidates in order, up to Limit items when limit is
// positive (all of them otherwise), applying FilterExpression only to the
// evaluated page. Per AWS semantics, Limit bounds the number of EVALUATED
// items rather than the number of post-filter matches: the returned
// scannedCount counts every evaluated item, while items only contains the
// ones that also pass the filter. lastEvaluatedKey is set to the last
// evaluated item's key when evaluation stopped early because Limit was
// reached while candidates remained, and is nil once candidates are
// exhausted (even if that happens to coincide with Limit). lastEvaluatedKey
// holds the attributes named in pageKeyNames.
func (m *MemoryStorage) evaluatePage(pageKeyNames []string, candidates []Item, filterExpr string, exprNames map[string]string, exprValues map[string]AttributeValue, limit int, readSize func(Item) int64) ([]Item, Item, int, error) {
	items := []Item{}

	// What the page has read, filtered out or not.
	var read int64

	for i, item := range candidates {
		match, err := m.filterItem(item, filterExpr, exprNames, exprValues)
		if err != nil {
			return nil, nil, 0, err
		}

		if match {
			items = append(items, m.copyItem(item))
		}

		scannedCount := i + 1
		read += readSize(item)

		// The item that takes the page over 1 MB is the last of it.
		if (limit > 0 && scannedCount >= limit) || read > maxPageSize {
			var lastEvaluatedKey Item

			if i+1 < len(candidates) {
				lastEvaluatedKey = keyAttributes(pageKeyNames, item)
			}

			return items, lastEvaluatedKey, scannedCount, nil
		}
	}

	return items, nil, len(candidates), nil
}

// Scan scans items from a table.
func (m *MemoryStorage) Scan(ctx context.Context, tableName, filterExpr string, exprNames map[string]string, exprValues map[string]AttributeValue, limit int, exclusiveStartKey Item, segment, totalSegments *int) ([]Item, Item, int, error) {
	return m.ScanIndex(ctx, tableName, "", false, filterExpr, exprNames, exprValues, limit, exclusiveStartKey, segment, totalSegments)
}

// ScanIndex scans the items that the secondary index holds, or those of the
// table when indexName is empty. With fetches, the filter and the result see
// the whole table items rather than what the index holds of them.
func (m *MemoryStorage) ScanIndex(_ context.Context, tableName, indexName string, fetches bool, filterExpr string, exprNames map[string]string, exprValues map[string]AttributeValue, limit int, exclusiveStartKey Item, segment, totalSegments *int) ([]Item, Item, int, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	td, exists := m.Tables[tableName]
	if !exists {
		return nil, nil, 0, &TableError{
			Code:    errCodeResourceNotFound,
			Message: fmt.Sprintf("Requested resource not found: Table: %s not found", tableName),
		}
	}

	if err := validateScanSegment(segment, totalSegments); err != nil {
		return nil, nil, 0, err
	}

	keySchema, err := resolveKeySchema(td.Table, indexName)
	if err != nil {
		return nil, nil, 0, err
	}

	// Validate the filter up front so an unparseable FilterExpression is rejected
	// even when the table is empty, instead of returning an empty result.
	if err := m.validateFilterExpression(filterExpr, exprNames, exprValues); err != nil {
		return nil, nil, 0, err
	}

	// Collect the segment's candidate items; filtering and Limit are applied
	// once the candidates are ordered by primary key and positioned past
	// ExclusiveStartKey (see evaluatePage).
	candidates := m.scanCandidateItems(td, segment, totalSegments)
	if indexName != "" {
		candidates = itemsInIndex(td.Table, keySchema, candidates)
		if !fetches {
			candidates = indexEntries(td.Table, indexName, candidates)
		}
	}

	items, lastKey, scannedCount, err := m.sortByKeyAndEvaluate(td.Table, keySchema, candidates, exclusiveStartKey, filterExpr, exprNames, exprValues, limit)
	if err != nil {
		return nil, nil, 0, err
	}

	return items, lastKey, scannedCount, nil
}

// sortByKeyAndEvaluate orders scan candidates by the key being scanned and then
// the primary key, positions past ExclusiveStartKey, and then evaluates up to
// Limit items against the filter via evaluatePage.
func (m *MemoryStorage) sortByKeyAndEvaluate(table *Table, keySchema []KeySchemaElement, candidates []Item, exclusiveStartKey Item, filterExpr string, exprNames map[string]string, exprValues map[string]AttributeValue, limit int) ([]Item, Item, int, error) {
	pageKeyNames := keyNames(keySchema, table.KeySchema)
	if err := validateStartKey(table, exclusiveStartKey, pageKeyNames); err != nil {
		return nil, nil, 0, err
	}

	page := orderAfterStartKey(candidates, pageKeyNames, exclusiveStartKey, true)

	return m.evaluatePage(pageKeyNames, page, filterExpr, exprNames, exprValues, limit, itemSize)
}

// scanCandidateItems walks every item and applies parallel-scan segment
// filtering, returning the segment's candidate items in table order.
// FilterExpression and Limit are applied afterward by the caller.
func (m *MemoryStorage) scanCandidateItems(td *tableData, segment, totalSegments *int) []Item {
	var candidates []Item

	for _, item := range td.Items {
		// Only a segmented scan needs the key, to tell the segment of the item.
		if segment != nil && !scanSegmentMatches(m.serializeKey(td.Table, item), segment, totalSegments) {
			continue
		}

		candidates = append(candidates, item)
	}

	return candidates
}

func validateScanSegment(segment, totalSegments *int) error {
	if segment == nil && totalSegments == nil {
		return nil
	}

	if segment == nil || totalSegments == nil {
		return &TableError{
			Code:    errCodeValidation,
			Message: "Segment and TotalSegments must be specified together",
		}
	}

	if *totalSegments <= 0 {
		return &TableError{
			Code:    errCodeValidation,
			Message: "TotalSegments must be greater than zero",
		}
	}

	if *segment < 0 || *segment >= *totalSegments {
		return &TableError{
			Code:    errCodeValidation,
			Message: "Segment must be greater than or equal to zero and less than TotalSegments",
		}
	}

	return nil
}

func scanSegmentMatches(key string, segment, totalSegments *int) bool {
	if segment == nil || totalSegments == nil {
		return true
	}

	h := fnv.New64a()
	_, _ = h.Write([]byte(key))

	//nolint:gosec // totalSegments is validated to be positive before this helper is called.
	return int(h.Sum64()%uint64(*totalSegments)) == *segment
}

// validateItemKey validates the table key and index key attributes of an item
// about to be written.
func validateItemKey(table *Table, item Item) error {
	if err := validateKeyAttributes(table, item, false); err != nil {
		return err
	}

	if mismatch := indexKeyTypeMismatch(table, item); mismatch != "" {
		return newValidationException(mismatch)
	}

	return validateIndexKeyValues(table, item)
}

func validateKey(table *Table, key Item) error {
	return validateKeyAttributes(table, key, true)
}

func validateKeyAttributes(table *Table, item Item, keyOnly bool) error {
	if item == nil {
		return newKeySchemaValidationException()
	}

	if keyOnly && len(item) != len(table.KeySchema) {
		return newKeySchemaValidationException()
	}

	attrTypes := keyAttributeTypes(table)

	for _, ks := range table.KeySchema {
		av, ok := item[ks.AttributeName]
		if !ok {
			return newKeySchemaValidationException()
		}

		if !matchesKeyAttributeType(av, attrTypes[ks.AttributeName]) {
			return newKeySchemaValidationException()
		}

		if kind := emptyValueKind(&av); kind != "" {
			return newValidationException(fmt.Sprintf(msgEmptyKey, kind, ks.AttributeName))
		}
	}

	return nil
}

func keyAttributeTypes(table *Table) map[string]string {
	types := make(map[string]string, len(table.AttributeDefinitions))
	for _, def := range table.AttributeDefinitions {
		types[def.AttributeName] = def.AttributeType
	}

	return types
}

//nolint:gocritic // AttributeValue is passed by value consistently in storage helpers.
func matchesKeyAttributeType(av AttributeValue, attrType string) bool {
	switch attrType {
	case "S":
		return av.S != nil
	case "N":
		return av.N != nil
	case "B":
		return av.B != nil
	default:
		return false
	}
}

func newKeySchemaValidationException() *TableError {
	return newValidationException(msgKeySchemaMismatch)
}

func newValidationException(message string) *TableError {
	return &TableError{Code: errCodeValidation, Message: message}
}

// copyItem creates a deep copy of an item.
//
//nolint:gocritic // rangeValCopy: intentional copy for deep clone operation.
func (m *MemoryStorage) copyItem(item Item) Item {
	if item == nil {
		return nil
	}

	result := make(Item)

	for k, v := range item {
		result[k] = m.copyAttributeValue(v)
	}

	return result
}

// copyAttributeValue creates a deep copy of an attribute value.
//
// clonePtr returns a pointer to a copy of the pointed-to value, or nil.
func clonePtr[T any](p *T) *T {
	if p == nil {
		return nil
	}

	v := *p

	return &v
}

// cloneSlice returns a shallow copy of the slice, preserving nil.
func cloneSlice[T any](s []T) []T {
	if s == nil {
		return nil
	}

	c := make([]T, len(s))
	copy(c, s)

	return c
}

// cloneByteSlices deep-copies a slice of byte slices (DynamoDB BS), preserving nil.
func cloneByteSlices(s [][]byte) [][]byte {
	if s == nil {
		return nil
	}

	c := make([][]byte, len(s))
	for i, b := range s {
		c[i] = cloneSlice(b)
	}

	return c
}

//nolint:gocritic // hugeParam: AttributeValue passed by value intentionally.
func (m *MemoryStorage) copyAttributeValue(av AttributeValue) AttributeValue {
	result := AttributeValue{
		S:    clonePtr(av.S),
		N:    clonePtr(av.N),
		B:    cloneSlice(av.B),
		SS:   cloneSlice(av.SS),
		NS:   cloneSlice(av.NS),
		BS:   cloneByteSlices(av.BS),
		NULL: clonePtr(av.NULL),
		BOOL: clonePtr(av.BOOL),
	}

	if av.M != nil {
		mapCopy := make(map[string]*AttributeValue, len(av.M))

		for k, v := range av.M {
			copied := m.copyAttributeValue(*v)
			mapCopy[k] = &copied
		}

		result.M = mapCopy
	}

	if av.L != nil {
		listCopy := make([]*AttributeValue, len(av.L))

		for i, v := range av.L {
			copied := m.copyAttributeValue(*v)
			listCopy[i] = &copied
		}

		result.L = listCopy
	}

	return result
}

// extractKey extracts the primary key from an item.
func (m *MemoryStorage) extractKey(table *Table, item Item) Item {
	return keyAttributes(keyNames(table.KeySchema), item)
}

// keyAttributes returns the item's attributes named in names.
func keyAttributes(names []string, item Item) Item {
	key := make(Item, len(names))

	for _, name := range names {
		if val, ok := item[name]; ok {
			key[name] = val
		}
	}

	return key
}

// extractPartitionKeyValue returns the value a key condition expression fixes
// the partition key to, or nil. An expression that does not parse also gives
// nil; Query reports its fault when it validates the expression.
func (m *MemoryStorage) extractPartitionKeyValue(keyCondExpr, partitionKeyName string, exprNames map[string]string, exprValues map[string]AttributeValue) *AttributeValue {
	clause, err := parseCondition(ConditionInput{Expression: keyCondExpr, ExprNames: exprNames, ExprValues: exprValues})
	if err != nil {
		return nil
	}

	return clause.equals[partitionKeyName]
}

// filterItem reports whether an item passes a filter expression, where an
// empty expression passes everything.
func (m *MemoryStorage) filterItem(item Item, filterExpr string, exprNames map[string]string, exprValues map[string]AttributeValue) (bool, error) {
	if filterExpr == "" {
		return true, nil
	}

	return m.evaluateFilterExpression(item, filterExpr, exprNames, exprValues)
}

// validateFilterExpression rejects an unparseable FilterExpression up front, so
// the error surfaces even when no item is evaluated (empty table or zero key
// matches) rather than only when an item happens to be scanned.
func (m *MemoryStorage) validateFilterExpression(filterExpr string, exprNames map[string]string, exprValues map[string]AttributeValue) error {
	if filterExpr == "" {
		return nil
	}

	// evaluateFilterExpression returns a ValidationException TableError on a
	// parse error; the match result against the synthetic item is discarded.
	_, err := m.evaluateFilterExpression(Item{}, filterExpr, exprNames, exprValues)

	return err
}

// invalidKeyConditionExpression builds the ValidationException returned for an
// unparseable KeyConditionExpression.
func invalidKeyConditionExpression(err error) *TableError {
	return &TableError{
		Code:    errCodeValidation,
		Message: fmt.Sprintf("Invalid KeyConditionExpression: %s", err),
	}
}

// evaluateFilterExpression evaluates a filter expression against an item. An
// expression the parser cannot handle is a ValidationException, matching
// DynamoDB; it must never silently match (or filter out) items.
func (m *MemoryStorage) evaluateFilterExpression(item Item, filterExpr string, exprNames map[string]string, exprValues map[string]AttributeValue) (bool, error) {
	result, err := evaluateCondition(item, ConditionInput{
		Expression: filterExpr,
		ExprNames:  exprNames,
		ExprValues: exprValues,
	})
	if err != nil {
		return false, &TableError{
			Code:    errCodeValidation,
			Message: fmt.Sprintf("Invalid FilterExpression: %s", err),
		}
	}

	return result, nil
}

// applyUpdateExpression applies an update expression to an item.
// Supports SET, ADD, DELETE, and REMOVE clauses. A malformed expression, or one
// that cannot be evaluated against the item, is a ValidationException; the
// item passed in is never modified.
func (m *MemoryStorage) applyUpdateExpression(item Item, updateExpr string, exprNames map[string]string, exprValues map[string]AttributeValue) (Item, error) {
	clauses, err := parseUpdateClauses(updateExpr)
	if err != nil {
		return nil, err
	}

	// Work on a copy so that a clause that fails halfway leaves the stored item
	// as it was. SET operands read from a second copy, the item before the
	// update.
	source := m.copyItem(item)
	item = m.copyItem(item)

	for _, clause := range clauses {
		actions, err := parseUpdateActions(clause, exprNames)
		if err != nil {
			return nil, err
		}

		switch clause.action {
		case updateActionSet:
			err = applySetActions(item, source, actions, exprValues)
		case updateActionAdd:
			err = applyAddActions(item, actions, exprValues)
		case updateActionDel:
			err = applyDeleteActions(item, actions, exprValues)
		case updateActionRem:
			applyRemoveActions(item, actions)
		}

		if err != nil {
			return nil, err
		}
	}

	return item, nil
}

func (m *MemoryStorage) applyValidatedUpdateExpression(table *Table, item Item, updateExpr string, exprNames map[string]string, exprValues map[string]AttributeValue) (Item, error) {
	if err := validateUpdateExpressionDoesNotTouchKeys(updateExpr, exprNames, table.KeySchema); err != nil {
		return nil, err
	}

	updated, err := m.applyUpdateExpression(item, updateExpr, exprNames, exprValues)
	if err != nil {
		return nil, err
	}

	if err := validateUpdatedIndexKeys(table, updated, updateExpr, exprNames); err != nil {
		return nil, err
	}

	return updated, nil
}

// validateUpdateExpressionDoesNotTouchKeys rejects an update expression that is
// malformed or that modifies a key attribute.
func validateUpdateExpressionDoesNotTouchKeys(updateExpr string, exprNames map[string]string, keySchema []KeySchemaElement) error {
	if updateExpr == "" {
		return nil
	}

	clauses, err := parseUpdateClauses(updateExpr)
	if err != nil {
		return err
	}

	keyNames := make(map[string]struct{}, len(keySchema))
	for _, key := range keySchema {
		keyNames[key.AttributeName] = struct{}{}
	}

	for _, clause := range clauses {
		actions, err := parseUpdateActions(clause, exprNames)
		if err != nil {
			return err
		}

		for _, action := range actions {
			attrName := action.path[0].name
			if _, ok := keyNames[attrName]; ok {
				return &TableError{
					Code:    errCodeValidation,
					Message: "One or more parameter values were invalid: Cannot update key attribute " + attrName,
				}
			}
		}
	}

	return nil
}

// msgUndefinedValue starts the refusal of a value that an expression uses and
// the request does not define.
const msgUndefinedValue = "An expression attribute value used in expression is not defined; attribute value: "

// lookupValuePlaceholder returns the expression attribute value for name, which
// an update expression uses.
func lookupValuePlaceholder(name string, exprValues map[string]AttributeValue) (AttributeValue, error) {
	val, ok := exprValues[name]
	if !ok {
		return AttributeValue{}, newValidationException(updateExpressionPrefix + msgUndefinedValue + name)
	}

	return val, nil
}

// attributeTypeDescriptor returns the DynamoDB type descriptor (S, N, M, ...)
// of av, or "" when av has no type set.
func attributeTypeDescriptor(av *AttributeValue) string {
	for _, typ := range attributeTypeDescriptors {
		if matchesAttributeType(*av, typ) {
			return typ
		}
	}

	return ""
}

// addAttributeValue merges a new value into an existing attribute for the ADD
// operation. A sum that DynamoDB cannot store is a ValidationException.
func addAttributeValue(existing *AttributeValue, exists bool, val *AttributeValue) (AttributeValue, error) {
	switch {
	case val.N != nil:
		if !exists || existing.N == nil {
			return *val, nil
		}

		result, err := addNumbers(*existing.N, *val.N)
		if err != nil {
			return AttributeValue{}, err
		}

		return AttributeValue{N: &result}, nil

	case len(val.SS) > 0:
		if !exists || len(existing.SS) == 0 {
			return *val, nil
		}

		return AttributeValue{SS: mergeStringSet(existing.SS, val.SS)}, nil

	case len(val.NS) > 0:
		if !exists || len(existing.NS) == 0 {
			return *val, nil
		}

		return AttributeValue{NS: mergeStringSet(existing.NS, val.NS)}, nil

	case len(val.BS) > 0:
		if !exists || len(existing.BS) == 0 {
			return *val, nil
		}

		added := subtractBinarySet(val.BS, existing.BS)

		return AttributeValue{BS: append(existing.BS, added...)}, nil

	default:
		return *val, nil
	}
}

// addNumbers adds two DynamoDB number strings.
func addNumbers(a, b string) (string, error) {
	x, okA := parseNumber(a)
	y, okB := parseNumber(b)

	if !okA || !okB {
		return a, nil
	}

	return storedNumber(new(big.Rat).Add(x, y))
}

// mergeStringSet merges two string slices, removing duplicates.
func mergeStringSet(existing, additions []string) []string {
	set := make(map[string]struct{}, len(existing))
	for _, v := range existing {
		set[v] = struct{}{}
	}

	for _, v := range additions {
		set[v] = struct{}{}
	}

	result := make([]string, 0, len(set))
	for v := range set {
		result = append(result, v)
	}

	sort.Strings(result)

	return result
}

// subtractStringSet removes elements in removals from existing.
func subtractStringSet(existing, removals []string) []string {
	remove := make(map[string]struct{}, len(removals))
	for _, v := range removals {
		remove[v] = struct{}{}
	}

	var result []string

	for _, v := range existing {
		if _, ok := remove[v]; !ok {
			result = append(result, v)
		}
	}

	return result
}

// subtractBinarySet returns the elements of existing that are not in removals.
func subtractBinarySet(existing, removals [][]byte) [][]byte {
	var result [][]byte

	for _, v := range existing {
		if !slices.ContainsFunc(removals, func(r []byte) bool { return bytes.Equal(r, v) }) {
			result = append(result, v)
		}
	}

	return result
}

// TransactWriteItems executes a transactional write with all-or-nothing semantics.
func (m *MemoryStorage) TransactWriteItems(_ context.Context, items []TransactWriteItem) ([]CancellationReason, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	reasons := make([]CancellationReason, len(items))
	hasFailure := false

	// Every expression comes before any table and any key.
	for _, twi := range items {
		if err := checkTransactExpressions(twi); err != nil {
			return nil, err
		}
	}

	// Phase 1: Validate all conditions without modifying state.
	for i, twi := range items {
		reason, err := m.validateTransactWriteItem(twi)
		if err != nil {
			return nil, err
		}

		if reason != nil {
			reasons[i] = *reason
			hasFailure = true
		}
	}

	// Refused ahead of the conditions, as an invalid request is.
	if err := m.validateTransactTargets(items); err != nil {
		return nil, err
	}

	if hasFailure {
		return reasons, cancelTransaction(reasons)
	}

	// Phase 2: Apply all mutations atomically.
	for _, twi := range items {
		if err := m.applyTransactWriteItem(twi); err != nil {
			return nil, err
		}
	}

	m.saveLocked()

	return nil, nil // Success: nil CancellationReasons means no failures.
}

func countTransactWriteActions(twi TransactWriteItem) int {
	count := 0
	if twi.ConditionCheck != nil {
		count++
	}

	if twi.Delete != nil {
		count++
	}

	if twi.Put != nil {
		count++
	}

	if twi.Update != nil {
		count++
	}

	return count
}

// validateTransactWriteItem validates a single write item's condition without applying changes.
func (m *MemoryStorage) validateTransactWriteItem(twi TransactWriteItem) (*CancellationReason, error) {
	if countTransactWriteActions(twi) != 1 {
		return nil, newValidationException("TransactItems member must contain exactly one action")
	}

	switch {
	case twi.Put != nil:
		return m.validateTransactPut(twi.Put)
	case twi.Delete != nil:
		return m.validateTransactDelete(twi.Delete)
	case twi.Update != nil:
		return m.validateTransactUpdate(twi.Update)
	case twi.ConditionCheck != nil:
		return m.validateTransactConditionCheck(twi.ConditionCheck)
	}

	return nil, newValidationException("TransactItems member must contain exactly one action")
}

// validateTransactPut validates a Put action's item key and condition.
func (m *MemoryStorage) validateTransactPut(put *TransactPut) (*CancellationReason, error) {
	td, exists := m.Tables[put.TableName]
	if !exists {
		return nil, &TableError{Code: errCodeResourceNotFound, Message: fmt.Sprintf("Table: %s not found", put.TableName)}
	}

	// A wrong type cancels the transaction; an empty value refuses the request.
	if mismatch := tableKeyTypeMismatch(td.Table, put.Item); mismatch != "" {
		return &CancellationReason{Code: cancellationReasonValidationError, Message: mismatch}, nil
	}

	if err := validateKeyAttributes(td.Table, put.Item, false); err != nil {
		return nil, err
	}

	if mismatch := indexKeyTypeMismatch(td.Table, put.Item); mismatch != "" {
		return &CancellationReason{Code: cancellationReasonValidationError, Message: mismatch}, nil
	}

	if err := validateIndexKeyValues(td.Table, put.Item); err != nil {
		return nil, err
	}

	if err := checkItemSize(put.Item); err != nil {
		return nil, err
	}

	return m.checkTransactCondition(put.TableName, put.Item, ConditionInput{
		Expression:                          put.ConditionExpression,
		ExprNames:                           put.ExpressionAttributeNames,
		ExprValues:                          put.ExpressionAttributeValues,
		ReturnValuesOnConditionCheckFailure: put.ReturnValuesOnConditionCheckFailure,
	})
}

// validateTransactDelete validates a Delete action's key and condition.
func (m *MemoryStorage) validateTransactDelete(del *TransactDelete) (*CancellationReason, error) {
	td, exists := m.Tables[del.TableName]
	if !exists {
		return nil, &TableError{Code: errCodeResourceNotFound, Message: fmt.Sprintf("Table: %s not found", del.TableName)}
	}

	if reason := wrongTypedKeyReason(td.Table, del.Key); reason != nil {
		return reason, nil
	}

	if err := validateKey(td.Table, del.Key); err != nil {
		return nil, err
	}

	return m.checkTransactCondition(del.TableName, del.Key, ConditionInput{
		Expression:                          del.ConditionExpression,
		ExprNames:                           del.ExpressionAttributeNames,
		ExprValues:                          del.ExpressionAttributeValues,
		ReturnValuesOnConditionCheckFailure: del.ReturnValuesOnConditionCheckFailure,
	})
}

// validateTransactUpdate validates an Update action's key, update expression, and condition.
func (m *MemoryStorage) validateTransactUpdate(upd *TransactUpdate) (*CancellationReason, error) {
	td, exists := m.Tables[upd.TableName]
	if !exists {
		return nil, &TableError{Code: errCodeResourceNotFound, Message: fmt.Sprintf("Table: %s not found", upd.TableName)}
	}

	// Like the other faults of an expression, a change of a key attribute comes
	// before the keys of the request.
	if err := validateUpdateExpressionDoesNotTouchKeys(upd.UpdateExpression, upd.ExpressionAttributeNames, td.Table.KeySchema); err != nil {
		return nil, err
	}

	if reason := wrongTypedKeyReason(td.Table, upd.Key); reason != nil {
		return reason, nil
	}

	if err := validateKey(td.Table, upd.Key); err != nil {
		return nil, err
	}

	// An update that cannot be applied to the item it finds is refused only if
	// the condition holds; a false condition cancels the transaction instead.
	updateErr := m.checkUpdateExpressionEvaluates(td, upd)
	if updateErr != nil && !dependsOnItem(updateErr) {
		return nil, updateErr
	}

	reason, err := m.checkTransactCondition(upd.TableName, upd.Key, ConditionInput{
		Expression:                          upd.ConditionExpression,
		ExprNames:                           upd.ExpressionAttributeNames,
		ExprValues:                          upd.ExpressionAttributeValues,
		ReturnValuesOnConditionCheckFailure: upd.ReturnValuesOnConditionCheckFailure,
	})
	if err != nil || reason != nil {
		return reason, err
	}

	var wrongType *indexKeyTypeError
	if errors.As(updateErr, &wrongType) {
		return &CancellationReason{Code: cancellationReasonValidationError, Message: wrongType.mismatch}, nil
	}

	// An item that grows too large cancels the transaction.
	if tooLarge, ok := errors.AsType[*TableError](updateErr); ok && tooLarge.Message == msgUpdatedItemTooLarge {
		return &CancellationReason{Code: cancellationReasonValidationError, Message: msgUpdatedItemTooLarge}, nil
	}

	return nil, updateErr
}

// dependsOnItem reports whether err, from applying an update expression, can
// come from what the item holds rather than from the request alone.
func dependsOnItem(err error) bool {
	var refused *TableError

	if !errors.As(err, &refused) {
		return false
	}

	return slices.Contains([]string{
		msgIncorrectOperandType, msgMissingAttribute, msgInvalidDocumentPath,
		msgNumberOverflow, msgNumberUnderflow, msgNumberPrecision, msgUpdatedIndexKeyType,
		msgUpdatedItemTooLarge,
	}, refused.Message)
}

// checkUpdateExpressionEvaluates dry-runs upd's update expression against the
// current item so that an expression that cannot be evaluated rejects the whole
// transaction before any action is applied.
func (m *MemoryStorage) checkUpdateExpressionEvaluates(td *tableData, upd *TransactUpdate) error {
	if upd.UpdateExpression == "" {
		return nil
	}

	item, ok := td.Items[m.serializeKey(td.Table, upd.Key)]
	if !ok {
		item = upd.Key
	}

	updated, err := m.applyValidatedUpdateExpression(td.Table, item, upd.UpdateExpression, upd.ExpressionAttributeNames, upd.ExpressionAttributeValues)
	if err == nil && itemSize(updated) > maxItemSize {
		return newValidationException(msgUpdatedItemTooLarge)
	}

	return err
}

// validateTransactConditionCheck validates a ConditionCheck action's key and condition.
func (m *MemoryStorage) validateTransactConditionCheck(cc *TransactConditionCheck) (*CancellationReason, error) {
	td, exists := m.Tables[cc.TableName]
	if !exists {
		return nil, &TableError{Code: errCodeResourceNotFound, Message: fmt.Sprintf("Table: %s not found", cc.TableName)}
	}

	if reason := wrongTypedKeyReason(td.Table, cc.Key); reason != nil {
		return reason, nil
	}

	if err := validateKey(td.Table, cc.Key); err != nil {
		return nil, err
	}

	return m.checkTransactCondition(cc.TableName, cc.Key, ConditionInput{
		Expression:                          cc.ConditionExpression,
		ExprNames:                           cc.ExpressionAttributeNames,
		ExprValues:                          cc.ExpressionAttributeValues,
		ReturnValuesOnConditionCheckFailure: cc.ReturnValuesOnConditionCheckFailure,
	})
}

// checkTransactExpressions refuses the expressions of an action for what the
// request alone shows, which needs neither a table nor an item.
func checkTransactExpressions(twi TransactWriteItem) error {
	var cond ConditionInput

	switch {
	case twi.Put != nil:
		cond = newConditionInput(twi.Put.ConditionExpression, twi.Put.ExpressionAttributeNames, twi.Put.ExpressionAttributeValues, "")
	case twi.Delete != nil:
		cond = newConditionInput(twi.Delete.ConditionExpression, twi.Delete.ExpressionAttributeNames, twi.Delete.ExpressionAttributeValues, "")
	case twi.ConditionCheck != nil:
		check := twi.ConditionCheck
		cond = newConditionInput(check.ConditionExpression, check.ExpressionAttributeNames, check.ExpressionAttributeValues, "")
	case twi.Update != nil:
		upd := twi.Update
		if err := checkUpdateExpression(upd.UpdateExpression, upd.ExpressionAttributeNames, upd.ExpressionAttributeValues, nil); err != nil {
			return err
		}

		cond = newConditionInput(upd.ConditionExpression, upd.ExpressionAttributeNames, upd.ExpressionAttributeValues, "")
	}

	if _, err := evaluateCondition(nil, cond); err != nil {
		return newValidationException(conditionExpressionPrefix + err.Error())
	}

	if fault := twi.expressionUse().fault(); fault != "" {
		return newValidationException(fault)
	}

	return nil
}

// checkTransactCondition checks a condition against the existing item in a table.
// Must be called under lock.
func (m *MemoryStorage) checkTransactCondition(tableName string, keyOrItem Item, cond ConditionInput) (*CancellationReason, error) {
	td, exists := m.Tables[tableName]
	if !exists {
		return nil, &TableError{Code: errCodeResourceNotFound, Message: fmt.Sprintf("Table: %s not found", tableName)}
	}

	key := m.serializeKey(td.Table, keyOrItem)

	var existing Item
	if e, ok := td.Items[key]; ok {
		existing = e
	}

	// An expression that does not parse refuses the request; only its result
	// cancels the transaction.
	ok, err := evaluateCondition(existing, cond)
	if err != nil {
		return nil, newValidationException(conditionExpressionPrefix + err.Error())
	}

	if !ok {
		reason := &CancellationReason{Code: cancellationReasonConditionalCheckFailed}
		if cond.ReturnValuesOnConditionCheckFailure == ReturnValuesOnConditionCheckFailureAllOld && existing != nil {
			reason.Item = m.copyItem(existing)
		}

		return reason, nil
	}

	return nil, nil //nolint:nilnil // Condition passed, no cancellation reason.
}

// applyTransactWriteItem applies a single write item mutation. Must be called under lock.
// Update expressions are validated in the first transaction phase, so an error
// here is not expected.
func (m *MemoryStorage) applyTransactWriteItem(twi TransactWriteItem) error {
	switch {
	case twi.Put != nil:
		td := m.Tables[twi.Put.TableName]
		key := m.serializeKey(td.Table, twi.Put.Item)
		old := td.Items[key]
		td.Items[key] = m.copyItem(twi.Put.Item)
		m.recordChange(td.Table, old, td.Items[key], nil)

	case twi.Delete != nil:
		td := m.Tables[twi.Delete.TableName]
		key := m.serializeKey(td.Table, twi.Delete.Key)
		old := td.Items[key]
		delete(td.Items, key)
		m.recordChange(td.Table, old, nil, nil)

	case twi.Update != nil:
		td := m.Tables[twi.Update.TableName]
		key := m.serializeKey(td.Table, twi.Update.Key)

		old := td.Items[key]

		item := old
		if item == nil {
			item = m.copyItem(twi.Update.Key)
		}

		if twi.Update.UpdateExpression != "" {
			updated, err := m.applyUpdateExpression(item, twi.Update.UpdateExpression, twi.Update.ExpressionAttributeNames, twi.Update.ExpressionAttributeValues)
			if err != nil {
				return err
			}

			item = updated
		}

		td.Items[key] = item
		m.recordChange(td.Table, old, item, nil)
	case twi.ConditionCheck != nil:
	}

	return nil
}

// TransactGetItems retrieves multiple items transactionally.
func (m *MemoryStorage) TransactGetItems(_ context.Context, items []TransactGetItem) ([]Item, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	results := make([]Item, len(items))
	reasons := make([]CancellationReason, len(items))
	cancelled := false

	for i, tgi := range items {
		if tgi.Get == nil {
			return nil, newValidationException("TransactGetItems member must contain Get")
		}

		td, exists := m.Tables[tgi.Get.TableName]
		if !exists {
			return nil, &TableError{
				Code:    errCodeResourceNotFound,
				Message: fmt.Sprintf("Requested resource not found: Table: %s not found", tgi.Get.TableName),
			}
		}

		if err := validateKey(td.Table, tgi.Get.Key); err != nil {
			reason, refused := keySchemaReason(err)
			if refused != nil {
				return nil, refused
			}

			reasons[i] = *reason
			cancelled = true

			continue
		}

		key := m.serializeKey(td.Table, tgi.Get.Key)
		if item, ok := td.Items[key]; ok {
			results[i] = m.copyItem(item)
		}
	}

	if cancelled {
		return nil, &cancelledReadError{refusal: cancelTransaction(reasons), reasons: reasons}
	}

	return results, nil
}

// BatchWriteItem writes/deletes multiple items across tables.
func (m *MemoryStorage) BatchWriteItem(_ context.Context, requestItems map[string][]WriteRequest) (map[string][]WriteRequest, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	// Every request is validated before any is applied, because one invalid
	// request rejects the whole call.
	for tableName, requests := range requestItems {
		td, exists := m.Tables[tableName]
		if !exists {
			return nil, &TableError{
				Code:    errCodeResourceNotFound,
				Message: fmt.Sprintf("Requested resource not found: Table: %s not found", tableName),
			}
		}

		keys := make(requestedKeys, len(requests))

		for _, req := range requests {
			if err := validateWriteRequest(td.Table, req); err != nil {
				return nil, err
			}

			if err := keys.add(m.serializeKey(td.Table, req.target())); err != nil {
				return nil, err
			}
		}
	}

	for tableName, requests := range requestItems {
		for _, req := range requests {
			m.applyWriteRequest(m.Tables[tableName], req)
		}
	}

	m.saveLocked()

	// kumo processes all items; never returns UnprocessedItems.
	return nil, nil //nolint:nilnil // Intentional: nil UnprocessedItems means all items were processed.
}

// validateWriteRequest checks that a write request has exactly one action with
// a valid key for the table.
func validateWriteRequest(table *Table, req WriteRequest) error {
	if countBatchWriteActions(req) != 1 {
		return newValidationException("WriteRequest must contain exactly one action")
	}

	if req.PutRequest != nil {
		if err := validateItemKey(table, req.PutRequest.Item); err != nil {
			return err
		}

		return checkItemSize(req.PutRequest.Item)
	}

	return validateKey(table, req.DeleteRequest.Key)
}

// applyWriteRequest applies a validated write request. Must be called under lock.
func (m *MemoryStorage) applyWriteRequest(td *tableData, req WriteRequest) {
	key := m.serializeKey(td.Table, req.target())
	old := td.Items[key]

	if req.PutRequest != nil {
		td.Items[key] = m.copyItem(req.PutRequest.Item)
	} else {
		delete(td.Items, key)
	}

	m.recordChange(td.Table, old, td.Items[key], nil)
}

func countBatchWriteActions(req WriteRequest) int {
	count := 0
	if req.PutRequest != nil {
		count++
	}

	if req.DeleteRequest != nil {
		count++
	}

	return count
}

// BatchGetItem retrieves multiple items across tables.
func (m *MemoryStorage) BatchGetItem(_ context.Context, requestItems map[string]KeysAndAttributes) (map[string][]Item, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	responses := make(map[string][]Item)

	for tableName, ka := range requestItems {
		td, exists := m.Tables[tableName]
		if !exists {
			return nil, &TableError{
				Code:    errCodeResourceNotFound,
				Message: fmt.Sprintf("Requested resource not found: Table: %s not found", tableName),
			}
		}

		// DynamoDB includes every requested table in Responses, as an empty
		// list when none of the keys matched.
		items := make([]Item, 0, len(ka.Keys))
		keys := make(requestedKeys, len(ka.Keys))

		for _, key := range ka.Keys {
			if err := validateKey(td.Table, key); err != nil {
				return nil, err
			}

			keyStr := m.serializeKey(td.Table, key)
			if err := keys.add(keyStr); err != nil {
				return nil, err
			}

			if item, ok := td.Items[keyStr]; ok {
				items = append(items, m.copyItem(item))
			}
		}

		responses[tableName] = items
	}

	return responses, nil
}

// UpdateTimeToLive updates the TTL configuration for a table.
func (m *MemoryStorage) UpdateTimeToLive(_ context.Context, tableName, attributeName string, enabled bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	td, exists := m.Tables[tableName]
	if !exists {
		return &TableError{
			Code:    errCodeResourceNotFound,
			Message: fmt.Sprintf("Requested resource not found: Table: %s not found", tableName),
		}
	}

	if err := checkTimeToLiveChange(td.Table, attributeName, enabled); err != nil {
		return err
	}

	td.Table.TTLAttributeName = attributeName
	td.Table.TTLEnabled = enabled

	m.saveLocked()

	return nil
}

// checkTimeToLiveChange refuses a change that does not switch Time to Live on or
// off, or that names another attribute while it is on.
func checkTimeToLiveChange(table *Table, attributeName string, enabled bool) error {
	switch {
	case table.TTLEnabled && table.TTLAttributeName != attributeName:
		return newValidationException("TimeToLive is active on a different AttributeName: current AttributeName is " +
			table.TTLAttributeName)
	case enabled && table.TTLEnabled:
		return newValidationException("TimeToLive is already enabled")
	case !enabled && !table.TTLEnabled:
		return newValidationException("TimeToLive is already disabled")
	default:
		return nil
	}
}

// DescribeTimeToLive returns the TTL configuration for a table.
func (m *MemoryStorage) DescribeTimeToLive(_ context.Context, tableName string) (string, bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	td, exists := m.Tables[tableName]
	if !exists {
		return "", false, &TableError{Code: errCodeResourceNotFound, Message: "Requested resource not found"}
	}

	return td.Table.TTLAttributeName, td.Table.TTLEnabled, nil
}

// recordChange publishes what a write did to an item to the table's stream.
// oldItem is nil for an item that was not there and newItem for one that is
// gone, and a write that changes nothing publishes no record. identity is set
// for a change that no request made. Must be called under m.mu.
func (m *MemoryStorage) recordChange(table *Table, oldItem, newItem Item, identity *streams.Identity) {
	if !table.StreamEnabled || table.LatestStreamArn == "" {
		return
	}

	eventName, item := streams.OperationTypeModify, newItem

	switch {
	case oldItem == nil && newItem == nil:
		return
	case oldItem == nil:
		eventName = streams.OperationTypeInsert
	case newItem == nil:
		eventName, item = streams.OperationTypeRemove, oldItem
	case sameItem(oldItem, newItem):
		return
	}

	key := m.extractKey(table, item)
	record := &streams.StreamRecord{
		EventID:        uuid.New().String(),
		EventName:      eventName,
		AwsRegion:      m.region,
		StreamViewType: table.StreamViewType,
		TableName:      table.Name,
		StreamARN:      table.LatestStreamArn,
		Keys:           convertItemToStreamAttrs(key),
		SizeBytes:      itemSize(key),
		UserIdentity:   identity,
	}

	// Include old/new images based on stream view type.
	switch table.StreamViewType {
	case "NEW_AND_OLD_IMAGES":
		record.OldImage = convertItemToStreamAttrs(oldItem)
		record.NewImage = convertItemToStreamAttrs(newItem)
		record.SizeBytes += itemSize(oldItem) + itemSize(newItem)
	case "NEW_IMAGE":
		record.NewImage = convertItemToStreamAttrs(newItem)
		record.SizeBytes += itemSize(newItem)
	case "OLD_IMAGE":
		record.OldImage = convertItemToStreamAttrs(oldItem)
		record.SizeBytes += itemSize(oldItem)
	case "KEYS_ONLY":
		// Only keys are included; already set above.
	} //nolint:wsl // Intentional empty case with comment.

	m.streamStore.PutRecord(record)
}

// sameItem reports whether two items hold the same data.
func sameItem(a, b Item) bool {
	if len(a) != len(b) {
		return false
	}

	for name := range a {
		other, ok := b[name]
		if !ok || !compareAttributeValues(a[name], other, "=") {
			return false
		}
	}

	return true
}

// convertItemToStreamAttrs converts DynamoDB Item to streams.AttributeValue map.
//
//nolint:gocritic // rangeValCopy: copy needed for value conversion.
func convertItemToStreamAttrs(item Item) map[string]streams.AttributeValue {
	if item == nil {
		return nil
	}

	result := make(map[string]streams.AttributeValue, len(item))

	for k, v := range item {
		result[k] = convertAttrToStreamAttr(v)
	}

	return result
}

// convertAttrToStreamAttr converts a single DynamoDB AttributeValue to streams.AttributeValue.
//
//nolint:gocritic // hugeParam: AttributeValue passed by value intentionally.
func convertAttrToStreamAttr(av AttributeValue) streams.AttributeValue {
	result := streams.AttributeValue{
		S:    clonePtr(av.S),
		N:    clonePtr(av.N),
		B:    cloneSlice(av.B),
		SS:   cloneSlice(av.SS),
		NS:   cloneSlice(av.NS),
		BS:   cloneByteSlices(av.BS),
		NULL: clonePtr(av.NULL),
		BOOL: clonePtr(av.BOOL),
	}

	if av.M != nil {
		m := make(map[string]*streams.AttributeValue, len(av.M))

		for k, v := range av.M {
			converted := convertAttrToStreamAttr(*v)
			m[k] = &converted
		}

		result.M = m
	}

	if av.L != nil {
		l := make([]*streams.AttributeValue, len(av.L))

		for i, v := range av.L {
			converted := convertAttrToStreamAttr(*v)
			l[i] = &converted
		}

		result.L = l
	}

	return result
}

// requireTableARNLocked refuses an ARN that names no table. Tables are the only
// resources kumo tags. Must be called under m.mu.
func (m *MemoryStorage) requireTableARNLocked(resourceArn string) error {
	for _, td := range m.Tables {
		if td.Table.TableARN == resourceArn {
			return nil
		}
	}

	return &TableError{
		Code:    errCodeResourceNotFound,
		Message: fmt.Sprintf("Requested resource not found: ResourceArn: %s not found", resourceArn),
	}
}

// ListTagsOfResource returns the tags for a given resource ARN.
func (m *MemoryStorage) ListTagsOfResource(_ context.Context, resourceArn string) ([]Tag, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if err := m.requireTableARNLocked(resourceArn); err != nil {
		return nil, err
	}

	tags, ok := m.Tags[resourceArn]
	if !ok {
		return []Tag{}, nil
	}

	// Return a copy to avoid external mutation.
	result := make([]Tag, len(tags))
	copy(result, tags)

	return result, nil
}

// TagResource adds or overwrites tags on a resource ARN.
func (m *MemoryStorage) TagResource(_ context.Context, resourceArn string, tags []Tag) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if err := m.requireTableARNLocked(resourceArn); err != nil {
		return err
	}

	existing := m.Tags[resourceArn]

	tagMap := make(map[string]int, len(existing))
	for i, tag := range existing {
		tagMap[tag.Key] = i
	}

	for _, newTag := range tags {
		if idx, ok := tagMap[newTag.Key]; ok {
			existing[idx].Value = newTag.Value
		} else {
			existing = append(existing, newTag)
			tagMap[newTag.Key] = len(existing) - 1
		}
	}

	m.Tags[resourceArn] = existing

	m.saveLocked()

	return nil
}

// UntagResource removes tags by key from a resource ARN.
func (m *MemoryStorage) UntagResource(_ context.Context, resourceArn string, tagKeys []string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if err := m.requireTableARNLocked(resourceArn); err != nil {
		return err
	}

	existing := m.Tags[resourceArn]
	if len(existing) == 0 {
		return nil
	}

	removeSet := make(map[string]struct{}, len(tagKeys))
	for _, key := range tagKeys {
		removeSet[key] = struct{}{}
	}

	var remaining []Tag

	for _, tag := range existing {
		if _, ok := removeSet[tag.Key]; !ok {
			remaining = append(remaining, tag)
		}
	}

	if len(remaining) == 0 {
		delete(m.Tags, resourceArn)
	} else {
		m.Tags[resourceArn] = remaining
	}

	m.saveLocked()

	return nil
}
