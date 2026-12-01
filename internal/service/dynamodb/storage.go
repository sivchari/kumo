package dynamodb

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"math/big"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/storage"
	"github.com/sivchari/kumo/internal/streams"
)

const (
	defaultRegion    = "us-east-1"
	defaultAccountID = "000000000000"
	updateActionAdd  = "ADD"
	updateActionDel  = "DELETE"
	updateActionRem  = "REMOVE"
	updateActionSet  = "SET"

	keyTypeHash  = "HASH"
	keyTypeRange = "RANGE"

	errCodeResourceNotFound    = "ResourceNotFoundException"
	errCodeValidation          = "ValidationException"
	errCodeTransactionCanceled = "TransactionCanceledException"

	msgConditionalRequestFailed = "The conditional request failed"
	msgMissingAttribute         = "The provided expression refers to an attribute that does not exist in the item"

	// Cancellation reason codes reported in a TransactionCanceledException.
	cancellationReasonNone                   = "None"
	cancellationReasonConditionalCheckFailed = "ConditionalCheckFailed"
	cancellationReasonValidationError        = "ValidationError"

	funcListAppend = "list_append"
)

// attributeTypeDescriptors lists the DynamoDB type descriptors in the order
// attributeTypeDescriptor probes them.
var attributeTypeDescriptors = []string{"S", "N", "B", "SS", "NS", "BS", "M", "L", "NULL", "BOOL"}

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
	mu          sync.RWMutex          `json:"-"`
	Tables      map[string]*tableData `json:"tables"`
	Tags        map[string][]Tag      `json:"tags,omitempty"`
	baseURL     string
	region      string
	dataDir     string
	stopTTL     chan struct{}
	stopOnce    sync.Once
	streamStore *streams.Store
}

type tableData struct {
	Table *Table          `json:"table"`
	Items map[string]Item `json:"items"`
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
		baseURL:     baseURL,
		region:      region,
		stopTTL:     make(chan struct{}),
		streamStore: streams.Global,
	}
	for _, o := range opts {
		o(s)
	}

	if s.dataDir != "" {
		_ = storage.Load(s.dataDir, "dynamodb", s)
	}

	go s.ttlReaper()

	return s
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
			m.deleteExpiredItems()
		}
	}
}

// deleteExpiredItems removes items whose TTL attribute is before the current time.
func (m *MemoryStorage) deleteExpiredItems() {
	m.mu.Lock()
	defer m.mu.Unlock()

	now := time.Now().Unix()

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
			delete(td.Items, key)
		}
	}

	m.saveLocked()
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

	return nil
}

// saveLocked persists the current state to disk while the caller holds the lock.
func (m *MemoryStorage) saveLocked() {
	if m.dataDir == "" {
		return
	}

	storage.ScheduleSave(m.dataDir, "dynamodb", m.MarshalJSON)
}

// Close stops the TTL reaper and saves the storage state to disk if persistence is enabled.
func (m *MemoryStorage) Close() error {
	m.stopOnce.Do(func() { close(m.stopTTL) })

	if m.dataDir == "" {
		return nil
	}

	if err := storage.Save(m.dataDir, "dynamodb", m); err != nil {
		return fmt.Errorf("failed to save: %w", err)
	}

	return nil
}

// CreateTable creates a new table.
func (m *MemoryStorage) CreateTable(_ context.Context, req *CreateTableRequest) (*Table, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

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

	tableClass := req.TableClass
	if tableClass == "" {
		tableClass = "STANDARD"
	}

	now := time.Now()

	table := &Table{
		Name:                   req.TableName,
		KeySchema:              req.KeySchema,
		AttributeDefinitions:   req.AttributeDefinitions,
		ProvisionedThroughput:  req.ProvisionedThroughput,
		GlobalSecondaryIndexes: req.GlobalSecondaryIndexes,
		LocalSecondaryIndexes:  req.LocalSecondaryIndexes,
		CreationDateTime:       now,
		TableStatus:            statusActive,
		ItemCount:              0,
		TableSizeBytes:         0,
		TableARN:               fmt.Sprintf("arn:aws:dynamodb:%s:%s:table/%s", m.region, defaultAccountID, req.TableName),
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

	table.StreamEnabled = true
	table.StreamViewType = req.StreamSpecification.StreamViewType
	table.LatestStreamArn = fmt.Sprintf("%s/stream/%s", table.TableARN, time.Now().Format("2006-01-02T15:04:05.000"))

	keySchema := make([]streams.KeySchemaElement, len(req.KeySchema))
	for i, ks := range req.KeySchema {
		keySchema[i] = streams.KeySchemaElement{
			AttributeName: ks.AttributeName,
			KeyType:       ks.KeyType,
		}
	}

	m.streamStore.RegisterStream(&streams.StreamInfo{
		StreamARN:      table.LatestStreamArn,
		TableName:      table.Name,
		StreamViewType: table.StreamViewType,
		StreamLabel:    time.Now().Format("2006-01-02T15:04:05.000"),
		StreamStatus:   "ENABLED",
		KeySchema:      keySchema,
		CreationTime:   time.Now(),
	})
}

// DeleteTable deletes a table.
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
	table.TableStatus = "DELETING"

	delete(m.Tables, tableName)

	m.saveLocked()

	return table, nil
}

// ListTables lists all tables.
func (m *MemoryStorage) ListTables(_ context.Context, exclusiveStartTableName string, limit int) ([]string, string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if limit <= 0 {
		limit = 100
	}

	names := make([]string, 0, len(m.Tables))
	for name := range m.Tables {
		names = append(names, name)
	}

	sort.Strings(names)

	startIdx := 0

	if exclusiveStartTableName != "" {
		for i, name := range names {
			if name > exclusiveStartTableName {
				startIdx = i

				break
			}
		}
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

	td.Table.ItemCount = int64(len(td.Items))

	return td.Table, nil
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

	if req.TableClass != "" && req.TableClass != td.Table.TableClass {
		td.Table.TableClass = req.TableClass
		td.Table.TableClassUpdatedAt = time.Now()
	}

	td.Table.ItemCount = int64(len(td.Items))

	m.saveLocked()

	return td.Table, nil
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

	if err := validateItemKey(td.Table, item); err != nil {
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

	if td.Table.StreamEnabled && td.Table.LatestStreamArn != "" {
		eventName := streams.OperationTypeInsert
		if existingItem != nil {
			eventName = streams.OperationTypeModify
		}

		m.emitStreamEvent(td.Table, eventName, m.extractKey(td.Table, item), existingItem, item)
	}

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

		if td.Table.StreamEnabled && td.Table.LatestStreamArn != "" {
			m.emitStreamEvent(td.Table, streams.OperationTypeRemove, key, existingItem, nil)
		}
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

	keyStr := m.serializeKey(td.Table, key)
	item, itemExists := td.Items[keyStr]

	var condItem Item
	if itemExists {
		condItem = item
	}

	if err := checkWriteCondition(condItem, cond); err != nil {
		return m.conditionCheckFailedItem(condItem, cond, err), err
	}

	var oldItem Item
	if itemExists {
		oldItem = m.copyItem(item)
	} else {
		item = m.copyItem(key)
	}

	if updateExpr != "" {
		updated, err := m.applyValidatedUpdateExpression(td.Table, item, updateExpr, exprNames, exprValues)
		if err != nil {
			return nil, err
		}

		item = updated
	}

	td.Items[keyStr] = item

	if td.Table.StreamEnabled && td.Table.LatestStreamArn != "" {
		eventName := streams.OperationTypeInsert
		if itemExists {
			eventName = streams.OperationTypeModify
		}

		m.emitStreamEvent(td.Table, eventName, key, oldItem, item)
	}

	m.saveLocked()

	return m.returnUpdateResult(returnValues, oldItem, item), nil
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
			Message: fmt.Sprintf("Invalid ConditionExpression: %s", err),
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

// returnUpdateResult selects the item to return per the ReturnValues option.
// UPDATED_OLD/UPDATED_NEW are simplified to the full old/new item; NONE returns nil.
func (m *MemoryStorage) returnUpdateResult(returnValues string, oldItem, newItem Item) Item {
	switch returnValues {
	case ReturnValuesAllOld, ReturnValuesUpdatedOld:
		return oldItem
	case ReturnValuesAllNew, ReturnValuesUpdatedNew:
		return m.copyItem(newItem)
	default:
		return nil
	}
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

	resolvedKeyCondExpr := keyCondExpr
	for placeholder, name := range exprNames {
		resolvedKeyCondExpr = strings.ReplaceAll(resolvedKeyCondExpr, placeholder, name)
	}

	// Validate expressions up front so unparseable ones are rejected even when no
	// item is evaluated (empty table or no key match).
	if resolvedKeyCondExpr != "" {
		if _, err := evaluateCondition(Item{}, ConditionInput{Expression: resolvedKeyCondExpr, ExprValues: exprValues}); err != nil {
			return nil, nil, 0, invalidKeyConditionExpression(err)
		}
	}

	if err := m.validateFilterExpression(filterExpr, exprNames, exprValues); err != nil {
		return nil, nil, 0, err
	}

	candidates, err := m.queryMatchingItems(td.Items, partitionKeyName, partitionKeyValue, resolvedKeyCondExpr, exprValues)
	if err != nil {
		return nil, nil, 0, err
	}

	pageKeyNames := keyNames(keySchema, td.Table.KeySchema)
	if err := validateStartKey(td.Table, exclusiveStartKey, pageKeyNames); err != nil {
		return nil, nil, 0, err
	}

	if err := m.validateStartKeyPartition(exclusiveStartKey, partitionKeyName, partitionKeyValue); err != nil {
		return nil, nil, 0, err
	}

	page := orderAfterStartKey(candidates, pageKeyNames, exclusiveStartKey, scanForward)

	items, lastKey, scannedCount, err := m.evaluatePage(pageKeyNames, page, filterExpr, exprNames, exprValues, limit)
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

	return m.attributeValuesEqual(itemVal, *partitionKeyValue)
}

// queryMatchingItems walks the table's items and returns those that match the
// partition key and the full key condition, in table order. Filtering and
// Limit are applied afterward, once the candidates are sorted by sort key and
// positioned past ExclusiveStartKey, so that Limit bounds evaluated items
// rather than post-filter matches (see evaluatePage).
func (m *MemoryStorage) queryMatchingItems(items map[string]Item, partitionKeyName string, partitionKeyValue *AttributeValue, resolvedKeyCondExpr string, exprValues map[string]AttributeValue) ([]Item, error) {
	var candidates []Item

	for _, item := range items {
		if !m.matchesPartitionKey(item, partitionKeyName, partitionKeyValue) {
			continue
		}

		// Full key condition covers RANGE conditions like >=, BETWEEN, begins_with.
		if resolvedKeyCondExpr != "" {
			ok, err := evaluateCondition(item, ConditionInput{Expression: resolvedKeyCondExpr, ExprValues: exprValues})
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
func (m *MemoryStorage) evaluatePage(pageKeyNames []string, candidates []Item, filterExpr string, exprNames map[string]string, exprValues map[string]AttributeValue, limit int) ([]Item, Item, int, error) {
	items := []Item{}

	for i, item := range candidates {
		match, err := m.filterItem(item, filterExpr, exprNames, exprValues)
		if err != nil {
			return nil, nil, 0, err
		}

		if match {
			items = append(items, m.copyItem(item))
		}

		scannedCount := i + 1
		if limit > 0 && scannedCount >= limit {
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
func (m *MemoryStorage) Scan(_ context.Context, tableName, filterExpr string, exprNames map[string]string, exprValues map[string]AttributeValue, limit int, exclusiveStartKey Item, segment, totalSegments *int) ([]Item, Item, int, error) {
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

	// Validate the filter up front so an unparseable FilterExpression is rejected
	// even when the table is empty, instead of returning an empty result.
	if err := m.validateFilterExpression(filterExpr, exprNames, exprValues); err != nil {
		return nil, nil, 0, err
	}

	// Collect the segment's candidate items; filtering and Limit are applied
	// once the candidates are ordered by primary key and positioned past
	// ExclusiveStartKey (see evaluatePage).
	candidates := m.scanCandidateItems(td, segment, totalSegments)

	items, lastKey, scannedCount, err := m.sortByKeyAndEvaluate(td.Table, candidates, exclusiveStartKey, filterExpr, exprNames, exprValues, limit)
	if err != nil {
		return nil, nil, 0, err
	}

	return items, lastKey, scannedCount, nil
}

// sortByKeyAndEvaluate orders scan candidates by primary key (Scan has no
// sort-key ordering), positions past ExclusiveStartKey, and then evaluates up
// to Limit items against the filter via evaluatePage.
func (m *MemoryStorage) sortByKeyAndEvaluate(table *Table, candidates []Item, exclusiveStartKey Item, filterExpr string, exprNames map[string]string, exprValues map[string]AttributeValue, limit int) ([]Item, Item, int, error) {
	pageKeyNames := keyNames(table.KeySchema)
	if err := validateStartKey(table, exclusiveStartKey, pageKeyNames); err != nil {
		return nil, nil, 0, err
	}

	page := orderAfterStartKey(candidates, pageKeyNames, exclusiveStartKey, true)

	return m.evaluatePage(pageKeyNames, page, filterExpr, exprNames, exprValues, limit)
}

// scanCandidateItems walks every item and applies parallel-scan segment
// filtering, returning the segment's candidate items in table order.
// FilterExpression and Limit are applied afterward by the caller.
func (m *MemoryStorage) scanCandidateItems(td *tableData, segment, totalSegments *int) []Item {
	var candidates []Item

	for _, item := range td.Items {
		key := m.serializeKey(td.Table, item)
		if !scanSegmentMatches(key, segment, totalSegments) {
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

// serializeKey creates a string key from the primary key attributes.
func (m *MemoryStorage) serializeKey(table *Table, item Item) string {
	var parts []string

	for _, ks := range table.KeySchema {
		if val, ok := item[ks.AttributeName]; ok {
			parts = append(parts, m.serializeAttributeValue(val))
		}
	}

	return strings.Join(parts, "|")
}

// serializeAttributeValue serializes an attribute value to a string.
//
//nolint:gocritic // hugeParam: AttributeValue must be passed by value to avoid mutation.
func (m *MemoryStorage) serializeAttributeValue(av AttributeValue) string {
	if av.S != nil {
		return "S:" + *av.S
	}

	if av.N != nil {
		return "N:" + *av.N
	}

	if av.B != nil {
		return "B:" + string(av.B)
	}

	return "NULL:" + uuid.New().String()
}

func validateItemKey(table *Table, item Item) error {
	return validateKeyAttributes(table, item, false)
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
	return newValidationException("The provided key element does not match the schema")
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

// extractPartitionKeyValue extracts the partition key value from a key condition expression.
func (m *MemoryStorage) extractPartitionKeyValue(keyCondExpr, partitionKeyName string, exprNames map[string]string, exprValues map[string]AttributeValue) *AttributeValue {
	if keyCondExpr == "" {
		return nil
	}

	// Simple parsing: look for "attrName = :value" pattern.
	expr := keyCondExpr
	for placeholder, name := range exprNames {
		expr = strings.ReplaceAll(expr, placeholder, name)
	}

	parts := strings.Split(expr, " AND ")

	for _, part := range parts {
		eqParts := strings.SplitN(strings.TrimSpace(part), "=", 2)
		if len(eqParts) != 2 {
			continue
		}

		if strings.TrimSpace(eqParts[0]) != partitionKeyName {
			continue
		}

		if val, ok := exprValues[strings.TrimSpace(eqParts[1])]; ok {
			return &val
		}
	}

	return nil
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

// attributeValuesEqual compares two attribute values for equality.
//
//nolint:gocritic // hugeParam: AttributeValue passed by value for comparison.
func (m *MemoryStorage) attributeValuesEqual(a, b AttributeValue) bool {
	if a.S != nil && b.S != nil {
		return *a.S == *b.S
	}

	if a.N != nil && b.N != nil {
		return *a.N == *b.N
	}

	if a.BOOL != nil && b.BOOL != nil {
		return *a.BOOL == *b.BOOL
	}

	return false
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
	// as it was.
	item = m.copyItem(item)

	for _, clause := range clauses {
		body := resolveUpdateNames(clause.body, exprNames)

		switch clause.action {
		case updateActionSet:
			item, err = applySetClause(item, body, exprValues)
			if err != nil {
				return nil, err
			}
		case updateActionAdd:
			item = applyAddClause(item, body, exprValues)
		case updateActionDel:
			item = applyDeleteClause(item, body, exprValues)
		case updateActionRem:
			item = applyRemoveClause(item, body)
		}
	}

	return item, nil
}

func (m *MemoryStorage) applyValidatedUpdateExpression(table *Table, item Item, updateExpr string, exprNames map[string]string, exprValues map[string]AttributeValue) (Item, error) {
	if err := validateUpdateExpressionDoesNotTouchKeys(updateExpr, exprNames, table.KeySchema); err != nil {
		return nil, err
	}

	return m.applyUpdateExpression(item, updateExpr, exprNames, exprValues)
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
		clause.body = resolveUpdateNames(clause.body, exprNames)

		for _, path := range updatedAttributePaths(clause) {
			attrName := topLevelAttribute(path)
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

func updatedAttributePaths(clause updateClause) []string {
	switch clause.action {
	case updateActionSet:
		assignments := splitAssignments(clause.body)
		paths := make([]string, 0, len(assignments))

		for _, assignment := range assignments {
			parts := strings.SplitN(strings.TrimSpace(assignment), "=", 2)
			if len(parts) == 2 {
				paths = append(paths, parts[0])
			}
		}

		return paths
	case updateActionAdd, updateActionDel:
		actions := strings.Split(clause.body, ",")
		paths := make([]string, 0, len(actions))

		for _, action := range actions {
			fields := strings.Fields(strings.TrimSpace(action))
			if len(fields) > 0 {
				paths = append(paths, fields[0])
			}
		}

		return paths
	case updateActionRem:
		return strings.Split(clause.body, ",")
	default:
		return nil
	}
}

func topLevelAttribute(path string) string {
	path = strings.TrimSpace(path)
	if idx := strings.IndexAny(path, ".["); idx >= 0 {
		return strings.TrimSpace(path[:idx])
	}

	return path
}

// applySetClause handles SET attr = :val, SET attr = if_not_exists(attr, :val)
// and SET attr = list_append(a, b). It returns a ValidationException when a
// list_append operand cannot be evaluated.
func applySetClause(item Item, clause string, exprValues map[string]AttributeValue) (Item, error) {
	assignments := splitAssignments(clause)
	for _, assignment := range assignments {
		parts := strings.SplitN(strings.TrimSpace(assignment), "=", 2)
		if len(parts) != 2 {
			continue
		}

		attrName := strings.TrimSpace(parts[0])
		valueExpr := strings.TrimSpace(parts[1])

		// Handle if_not_exists(attr, :val) — but only if not combined with arithmetic.
		if strings.HasPrefix(valueExpr, "if_not_exists(") && !containsArithmeticOp(valueExpr) {
			applyIfNotExists(item, attrName, valueExpr, exprValues)

			continue
		}

		if strings.HasPrefix(valueExpr, funcListAppend+"(") && strings.HasSuffix(valueExpr, ")") {
			val, err := evaluateListAppend(item, valueExpr, exprValues)
			if err != nil {
				return nil, err
			}

			item[attrName] = val

			continue
		}

		// Handle arithmetic: path + :val, path - :val, if_not_exists(...) + :val
		if val, ok := evaluateSetArithmetic(item, valueExpr, exprValues); ok {
			item[attrName] = val

			continue
		}

		if val, ok := exprValues[valueExpr]; ok {
			item[attrName] = val
		}
	}

	return item, nil
}

// evaluateListAppend evaluates list_append(a, b), where a and b are paths,
// placeholders or if_not_exists(...). Like DynamoDB it rejects, with a
// ValidationException, an operand that does not exist in the item and an
// operand that is not a list.
func evaluateListAppend(item Item, expr string, exprValues map[string]AttributeValue) (AttributeValue, error) {
	inner := strings.TrimSuffix(strings.TrimPrefix(expr, funcListAppend+"("), ")")

	args := splitAssignments(inner)
	if len(args) != 2 {
		return AttributeValue{}, newValidationException(fmt.Sprintf(
			"%sIncorrect number of operands for operator or function; operator or function: %s, number of operands: %d",
			updateExpressionPrefix, funcListAppend, len(args)))
	}

	var list []*AttributeValue

	for _, arg := range args {
		val, err := resolveListAppendOperand(item, strings.TrimSpace(arg), exprValues)
		if err != nil {
			return AttributeValue{}, err
		}

		if val.L == nil {
			return AttributeValue{}, newValidationException(fmt.Sprintf(
				"%sIncorrect operand type for operator or function; operator or function: %s, operand type: %s",
				updateExpressionPrefix, funcListAppend, attributeTypeDescriptor(&val)))
		}

		list = append(list, val.L...)
	}

	if list == nil {
		list = []*AttributeValue{}
	}

	return AttributeValue{L: list}, nil
}

// resolveListAppendOperand resolves one list_append operand to its value. A
// path that is absent from the item, or a value placeholder that was not
// supplied, is a ValidationException.
func resolveListAppendOperand(item Item, token string, exprValues map[string]AttributeValue) (AttributeValue, error) {
	if strings.HasPrefix(token, "if_not_exists(") {
		path, def, ok := splitIfNotExists(token)
		if !ok {
			return AttributeValue{}, newValidationException(updateExpressionPrefix + "Syntax error; token: " + token)
		}

		if val, found := resolveItemPath(item, path); found {
			return val, nil
		}

		return lookupValuePlaceholder(def, exprValues)
	}

	if strings.HasPrefix(token, ":") {
		return lookupValuePlaceholder(token, exprValues)
	}

	val, found := resolveItemPath(item, token)
	if !found {
		return AttributeValue{}, newValidationException(msgMissingAttribute)
	}

	return val, nil
}

// lookupValuePlaceholder returns the expression attribute value for name.
func lookupValuePlaceholder(name string, exprValues map[string]AttributeValue) (AttributeValue, error) {
	val, ok := exprValues[name]
	if !ok {
		return AttributeValue{}, newValidationException(
			"An expression attribute value used in expression is not defined; attribute value: " + name)
	}

	return val, nil
}

// splitIfNotExists splits if_not_exists(path, default) into its two arguments.
func splitIfNotExists(token string) (path, def string, ok bool) {
	inner := strings.TrimSuffix(strings.TrimPrefix(token, "if_not_exists("), ")")

	path, def, ok = strings.Cut(inner, ",")
	if !ok {
		return "", "", false
	}

	return strings.TrimSpace(path), strings.TrimSpace(def), true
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

// splitAssignments splits a SET clause into individual assignments, respecting parentheses.
func splitAssignments(clause string) []string {
	var result []string

	depth := 0
	start := 0

	for i, ch := range clause {
		switch ch {
		case '(':
			depth++
		case ')':
			depth--
		case ',':
			if depth == 0 {
				result = append(result, clause[start:i])
				start = i + 1
			}
		}
	}

	result = append(result, clause[start:])

	return result
}

// containsArithmeticOp checks if expression contains + or - operators outside of parentheses.
func containsArithmeticOp(expr string) bool {
	depth := 0

	for i, ch := range expr {
		switch ch {
		case '(':
			depth++
		case ')':
			depth--
		case '+', '-':
			if depth == 0 && i > 0 && expr[i-1] == ' ' {
				return true
			}
		}
	}

	return false
}

// evaluateSetArithmetic handles "path + :val" and "path - :val" expressions.
func evaluateSetArithmetic(item Item, expr string, exprValues map[string]AttributeValue) (AttributeValue, bool) {
	for _, op := range []string{" + ", " - "} {
		idx := strings.Index(expr, op)
		if idx == -1 {
			continue
		}

		leftToken := strings.TrimSpace(expr[:idx])
		rightToken := strings.TrimSpace(expr[idx+len(op):])

		left := resolveSetOperand(item, leftToken, exprValues)
		right := resolveSetOperand(item, rightToken, exprValues)

		if left.N == nil || right.N == nil {
			return AttributeValue{}, false
		}

		leftNum, okLeft := parseNumber(*left.N)
		rightNum, okRight := parseNumber(*right.N)

		if !okLeft || !okRight {
			return AttributeValue{}, false
		}

		result := new(big.Rat)
		if op == " + " {
			result.Add(leftNum, rightNum)
		} else {
			result.Sub(leftNum, rightNum)
		}

		resultStr := formatNumber(result)

		return AttributeValue{N: &resultStr}, true
	}

	return AttributeValue{}, false
}

// resolveSetOperand resolves a token to an AttributeValue for SET expressions.
// Supports: :placeholder, path, and if_not_exists(path, :default).
func resolveSetOperand(item Item, token string, exprValues map[string]AttributeValue) AttributeValue {
	if strings.HasPrefix(token, "if_not_exists(") {
		return resolveIfNotExists(item, token, exprValues)
	}

	if strings.HasPrefix(token, ":") {
		if val, ok := exprValues[token]; ok {
			return val
		}

		return AttributeValue{}
	}

	if val, ok := item[token]; ok {
		return val
	}

	return AttributeValue{}
}

// resolveIfNotExists evaluates if_not_exists(path, :default) and returns the resolved value.
func resolveIfNotExists(item Item, token string, exprValues map[string]AttributeValue) AttributeValue {
	inner := strings.TrimPrefix(token, "if_not_exists(")
	inner = strings.TrimSuffix(inner, ")")

	parts := strings.SplitN(inner, ",", 2)
	if len(parts) != 2 {
		return AttributeValue{}
	}

	path := strings.TrimSpace(parts[0])
	defaultPlaceholder := strings.TrimSpace(parts[1])

	if val, ok := item[path]; ok {
		return val
	}

	if val, ok := exprValues[defaultPlaceholder]; ok {
		return val
	}

	return AttributeValue{}
}

// applyIfNotExists handles the if_not_exists(attr, :val) function within a SET clause.
func applyIfNotExists(item Item, attrName, valueExpr string, exprValues map[string]AttributeValue) {
	inner := strings.TrimPrefix(valueExpr, "if_not_exists(")
	inner = strings.TrimSuffix(inner, ")")

	ifParts := strings.SplitN(inner, ",", 2)
	if len(ifParts) != 2 {
		return
	}

	checkAttr := strings.TrimSpace(ifParts[0])
	if _, exists := item[checkAttr]; exists {
		return
	}

	defaultPlaceholder := strings.TrimSpace(ifParts[1])

	if val, ok := exprValues[defaultPlaceholder]; ok {
		item[attrName] = val
	}
}

// applyAddClause handles ADD attr :val.
// For numbers: atomically increments the value.
// For sets (SS, NS, BS): adds elements to the set.
func applyAddClause(item Item, clause string, exprValues map[string]AttributeValue) Item {
	actions := strings.Split(clause, ",")
	for _, action := range actions {
		parts := strings.Fields(strings.TrimSpace(action))
		if len(parts) != 2 {
			continue
		}

		attrName := parts[0]
		valuePlaceholder := parts[1]

		val, ok := exprValues[valuePlaceholder]
		if !ok {
			continue
		}

		existing, exists := item[attrName]
		item[attrName] = addAttributeValue(&existing, exists, &val)
	}

	return item
}

// addAttributeValue merges a new value into an existing attribute for the ADD operation.
func addAttributeValue(existing *AttributeValue, exists bool, val *AttributeValue) AttributeValue {
	switch {
	case val.N != nil:
		if !exists || existing.N == nil {
			return *val
		}

		result := addNumbers(*existing.N, *val.N)

		return AttributeValue{N: &result}

	case len(val.SS) > 0:
		if !exists || len(existing.SS) == 0 {
			return *val
		}

		return AttributeValue{SS: mergeStringSet(existing.SS, val.SS)}

	case len(val.NS) > 0:
		if !exists || len(existing.NS) == 0 {
			return *val
		}

		return AttributeValue{NS: mergeStringSet(existing.NS, val.NS)}

	case len(val.BS) > 0:
		if !exists || len(existing.BS) == 0 {
			return *val
		}

		return AttributeValue{BS: append(existing.BS, val.BS...)}

	default:
		return *val
	}
}

// applyDeleteClause handles DELETE attr :val.
// Removes elements from a set (SS, NS, BS).
func applyDeleteClause(item Item, clause string, exprValues map[string]AttributeValue) Item {
	actions := strings.Split(clause, ",")
	for _, action := range actions {
		parts := strings.Fields(strings.TrimSpace(action))
		if len(parts) != 2 {
			continue
		}

		attrName := parts[0]
		valuePlaceholder := parts[1]

		val, ok := exprValues[valuePlaceholder]
		if !ok {
			continue
		}

		existing, exists := item[attrName]
		if !exists {
			continue
		}

		switch {
		// DELETE from StringSet
		case len(val.SS) > 0 && len(existing.SS) > 0:
			remaining := subtractStringSet(existing.SS, val.SS)
			if len(remaining) == 0 {
				delete(item, attrName)
			} else {
				item[attrName] = AttributeValue{SS: remaining}
			}

		// DELETE from NumberSet
		case len(val.NS) > 0 && len(existing.NS) > 0:
			remaining := subtractStringSet(existing.NS, val.NS)
			if len(remaining) == 0 {
				delete(item, attrName)
			} else {
				item[attrName] = AttributeValue{NS: remaining}
			}
		}
	}

	return item
}

// applyRemoveClause handles REMOVE attr1, attr2, ...
func applyRemoveClause(item Item, clause string) Item {
	attrs := strings.Split(clause, ",")
	for _, attr := range attrs {
		delete(item, strings.TrimSpace(attr))
	}

	return item
}

// addNumbers adds two DynamoDB number strings.
func addNumbers(a, b string) string {
	x, okA := parseNumber(a)
	y, okB := parseNumber(b)

	if !okA || !okB {
		return a
	}

	return formatNumber(new(big.Rat).Add(x, y))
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

// TransactWriteItems executes a transactional write with all-or-nothing semantics.
func (m *MemoryStorage) TransactWriteItems(_ context.Context, items []TransactWriteItem) ([]CancellationReason, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	reasons := make([]CancellationReason, len(items))
	hasFailure := false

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

	if hasFailure {
		fillCancellationReasons(reasons)

		return reasons, &TableError{
			Code:    errCodeTransactionCanceled,
			Message: "Transaction cancelled, please refer cancellation reasons for specific reasons [CancellationReason]",
		}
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

// fillCancellationReasons completes the reasons the way DynamoDB reports them:
// an item without an error has the code "None" and no message.
func fillCancellationReasons(reasons []CancellationReason) {
	for i := range reasons {
		switch reasons[i].Code {
		case "":
			reasons[i].Code = cancellationReasonNone
		case cancellationReasonConditionalCheckFailed:
			reasons[i].Message = msgConditionalRequestFailed
		}
	}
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

	if err := validateItemKey(td.Table, put.Item); err != nil {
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

	if err := validateKey(td.Table, upd.Key); err != nil {
		return nil, err
	}

	if err := validateUpdateExpressionDoesNotTouchKeys(upd.UpdateExpression, upd.ExpressionAttributeNames, td.Table.KeySchema); err != nil {
		return nil, err
	}

	if err := m.checkUpdateExpressionEvaluates(td, upd); err != nil {
		return nil, err
	}

	return m.checkTransactCondition(upd.TableName, upd.Key, ConditionInput{
		Expression:                          upd.ConditionExpression,
		ExprNames:                           upd.ExpressionAttributeNames,
		ExprValues:                          upd.ExpressionAttributeValues,
		ReturnValuesOnConditionCheckFailure: upd.ReturnValuesOnConditionCheckFailure,
	})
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

	_, err := m.applyUpdateExpression(item, upd.UpdateExpression, upd.ExpressionAttributeNames, upd.ExpressionAttributeValues)

	return err
}

// validateTransactConditionCheck validates a ConditionCheck action's key and condition.
func (m *MemoryStorage) validateTransactConditionCheck(cc *TransactConditionCheck) (*CancellationReason, error) {
	td, exists := m.Tables[cc.TableName]
	if !exists {
		return nil, &TableError{Code: errCodeResourceNotFound, Message: fmt.Sprintf("Table: %s not found", cc.TableName)}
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

	ok, err := evaluateCondition(existing, cond)
	if err != nil {
		return &CancellationReason{Code: cancellationReasonValidationError, Message: err.Error()}, nil //nolint:nilerr // Condition error is returned as cancellation reason, not as error.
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
		td.Items[key] = m.copyItem(twi.Put.Item)

	case twi.Delete != nil:
		td := m.Tables[twi.Delete.TableName]
		key := m.serializeKey(td.Table, twi.Delete.Key)
		delete(td.Items, key)

	case twi.Update != nil:
		td := m.Tables[twi.Update.TableName]
		key := m.serializeKey(td.Table, twi.Update.Key)

		item, ok := td.Items[key]
		if !ok {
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
	case twi.ConditionCheck != nil:
	}

	return nil
}

// TransactGetItems retrieves multiple items transactionally.
func (m *MemoryStorage) TransactGetItems(_ context.Context, items []TransactGetItem) ([]Item, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	results := make([]Item, len(items))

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
			return nil, err
		}

		key := m.serializeKey(td.Table, tgi.Get.Key)
		if item, ok := td.Items[key]; ok {
			results[i] = m.copyItem(item)
		}
	}

	return results, nil
}

// BatchWriteItem writes/deletes multiple items across tables.
func (m *MemoryStorage) BatchWriteItem(_ context.Context, requestItems map[string][]WriteRequest) (map[string][]WriteRequest, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	for tableName, requests := range requestItems {
		td, exists := m.Tables[tableName]
		if !exists {
			return nil, &TableError{
				Code:    errCodeResourceNotFound,
				Message: fmt.Sprintf("Requested resource not found: Table: %s not found", tableName),
			}
		}

		for _, req := range requests {
			if countBatchWriteActions(req) != 1 {
				return nil, newValidationException("WriteRequest must contain exactly one action")
			}

			switch {
			case req.PutRequest != nil:
				if err := validateItemKey(td.Table, req.PutRequest.Item); err != nil {
					return nil, err
				}

				key := m.serializeKey(td.Table, req.PutRequest.Item)
				td.Items[key] = m.copyItem(req.PutRequest.Item)
			case req.DeleteRequest != nil:
				if err := validateKey(td.Table, req.DeleteRequest.Key); err != nil {
					return nil, err
				}

				key := m.serializeKey(td.Table, req.DeleteRequest.Key)
				delete(td.Items, key)
			}
		}
	}

	m.saveLocked()

	// kumo processes all items; never returns UnprocessedItems.
	return nil, nil //nolint:nilnil // Intentional: nil UnprocessedItems means all items were processed.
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

		for _, key := range ka.Keys {
			if err := validateKey(td.Table, key); err != nil {
				return nil, err
			}

			keyStr := m.serializeKey(td.Table, key)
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
		return &TableError{Code: errCodeResourceNotFound, Message: "Requested resource not found"}
	}

	td.Table.TTLAttributeName = attributeName
	td.Table.TTLEnabled = enabled

	m.saveLocked()

	return nil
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

// emitStreamEvent publishes a stream record to the shared event store.
// Must be called under m.mu lock since it reads table metadata.
func (m *MemoryStorage) emitStreamEvent(table *Table, eventName streams.OperationType, keyItem, oldItem, newItem Item) {
	record := &streams.StreamRecord{
		EventID:        uuid.New().String(),
		EventName:      eventName,
		AwsRegion:      m.region,
		StreamViewType: table.StreamViewType,
		TableName:      table.Name,
		StreamARN:      table.LatestStreamArn,
		Keys:           convertItemToStreamAttrs(keyItem),
		SizeBytes:      100, // Approximate size.
	}

	// Include old/new images based on stream view type.
	switch table.StreamViewType {
	case "NEW_AND_OLD_IMAGES":
		record.OldImage = convertItemToStreamAttrs(oldItem)
		record.NewImage = convertItemToStreamAttrs(newItem)
	case "NEW_IMAGE":
		record.NewImage = convertItemToStreamAttrs(newItem)
	case "OLD_IMAGE":
		record.OldImage = convertItemToStreamAttrs(oldItem)
	case "KEYS_ONLY":
		// Only keys are included; already set above.
	} //nolint:wsl // Intentional empty case with comment.

	m.streamStore.PutRecord(record)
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

const continuousBackupsDisabled = "DISABLED"

// ListTagsOfResource returns the tags for a given resource ARN.
func (m *MemoryStorage) ListTagsOfResource(_ context.Context, resourceArn string) ([]Tag, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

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

// DescribeContinuousBackups returns the continuous backups status for a table.
func (m *MemoryStorage) DescribeContinuousBackups(_ context.Context, tableName string) (*ContinuousBackupsDescription, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if _, exists := m.Tables[tableName]; !exists {
		return nil, &TableError{
			Code:    "TableNotFoundException",
			Message: "Table not found: " + tableName,
		}
	}

	return &ContinuousBackupsDescription{
		ContinuousBackupsStatus: continuousBackupsDisabled,
		PointInTimeRecoveryDescription: PointInTimeRecoveryDescription{
			PointInTimeRecoveryStatus: continuousBackupsDisabled,
		},
	}, nil
}
