package dynamodb

import (
	"context"
	"errors"
	"fmt"
)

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
