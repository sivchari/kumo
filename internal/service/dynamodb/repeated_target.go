package dynamodb

// The refusals of a request that addresses one item twice, as DynamoDB words
// them.
const (
	msgRepeatedTransactItem = "Transaction request cannot include multiple operations on one item"
	msgRepeatedBatchKey     = "Provided list of item keys contains duplicates"
)

// requestedKeys holds the storage keys that a batch has addressed in one table.
type requestedKeys map[string]bool

// add records key and returns a ValidationException if the batch has
// addressed it before.
func (k requestedKeys) add(key string) error {
	if k[key] {
		return newValidationException(msgRepeatedBatchKey)
	}

	k[key] = true

	return nil
}

// target returns the item a validated write request puts, or the key it
// deletes.
func (r WriteRequest) target() Item {
	if r.PutRequest != nil {
		return r.PutRequest.Item
	}

	return r.DeleteRequest.Key
}

// target returns the table a validated write item addresses, and the item it
// puts or the key it names there.
func (t TransactWriteItem) target() (string, Item) {
	switch {
	case t.Put != nil:
		return t.Put.TableName, t.Put.Item
	case t.Delete != nil:
		return t.Delete.TableName, t.Delete.Key
	case t.Update != nil:
		return t.Update.TableName, t.Update.Key
	default:
		return t.ConditionCheck.TableName, t.ConditionCheck.Key
	}
}

// validateTransactTargets refuses a transaction with two operations on one
// item. Each operation must have been validated, and the lock be held.
func (m *MemoryStorage) validateTransactTargets(items []TransactWriteItem) error {
	seen := make(map[[2]string]bool, len(items))

	for _, item := range items {
		tableName, keyOrItem := item.target()

		target := [2]string{tableName, m.serializeKey(m.Tables[tableName].Table, keyOrItem)}
		if seen[target] {
			return newValidationException(msgRepeatedTransactItem)
		}

		seen[target] = true
	}

	return nil
}
