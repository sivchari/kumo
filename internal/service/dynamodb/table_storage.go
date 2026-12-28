package dynamodb

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"sort"
	"time"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/service"
)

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

	if limit <= 0 || limit > maxListTablesLimit {
		limit = maxListTablesLimit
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
