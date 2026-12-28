package dynamodb

import (
	"context"
	"errors"
	"fmt"
	"slices"
)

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
