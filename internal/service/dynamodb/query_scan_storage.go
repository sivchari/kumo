package dynamodb

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"hash/fnv"
	"slices"
	"sort"
	"strings"
)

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
