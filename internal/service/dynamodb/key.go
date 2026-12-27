package dynamodb

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"
)

// keyPartSeparator joins the hash and range parts of a storage key.
const keyPartSeparator = "|"

// repeatedNameMark precedes the number that tells apart saved items of one
// name. It is not valid UTF-8, so no name read from JSON holds it.
const repeatedNameMark = "\xff"

// Messages of the ValidationException for an empty string or binary value in a
// key attribute.
const (
	msgEmptyKey = "One or more parameter values are not valid. " +
		"The AttributeValue for a key attribute cannot contain an empty %s value. Key: %s"
	msgEmptyIndexKey = "One or more parameter values are not valid. " +
		"A value specified for a secondary index key is not supported. " +
		"The AttributeValue for a key attribute cannot contain an empty %s value. IndexName: %s, IndexKey: %s"
	msgEmptyUpdatedIndexKey = "One or more parameter values are not valid. " +
		"The update expression attempted to update a secondary index key to a value that is not supported. " +
		"The AttributeValue for a key attribute cannot contain an empty %s value."
)

// Messages of the refusal of a value of another type than the one an index key
// is defined with. PutItem, BatchWriteItem and a transaction name the key;
// UpdateItem does not.
const (
	msgIndexKeyType = "One or more parameter values were invalid: " +
		"Type mismatch for Index Key %s Expected: %s Actual: %s IndexName: %s"
	msgUpdatedIndexKeyType = "The update expression attempted to update the secondary index key to unsupported type"
)

// indexKeyTypeError refuses an update that would leave an index key with a
// value of another type. It unwraps to the refusal of UpdateItem, and mismatch
// is what a transaction reports instead.
type indexKeyTypeError struct {
	refusal  *TableError
	mismatch string
}

func (e *indexKeyTypeError) Error() string { return e.refusal.Error() }

// Unwrap returns the refusal of UpdateItem.
func (e *indexKeyTypeError) Unwrap() error { return e.refusal }

// keyPartEscaper keeps a separator inside a string value from ending its part.
var keyPartEscaper = strings.NewReplacer(`\`, `\\`, keyPartSeparator, `\`+keyPartSeparator)

// itemMap holds the items of a table or backup under their storage keys.
type itemMap map[string]Item

// serializeKey returns the key an item is stored under, built from its primary
// key attributes.
//
// Storage keys are saved as JSON object names, so they must stay valid UTF-8,
// and two different primary keys must never share one.
func (m *MemoryStorage) serializeKey(table *Table, item Item) string {
	var parts []string

	for _, ks := range table.KeySchema {
		if val, ok := item[ks.AttributeName]; ok {
			parts = append(parts, serializeKeyValue(&val))
		}
	}

	return strings.Join(parts, keyPartSeparator)
}

// serializeKeyValue returns the storage key part of a key attribute value.
//
// Numbers are written canonically, since DynamoDB compares them by value, and
// binary in hex, which keeps the byte order of the values.
func serializeKeyValue(av *AttributeValue) string {
	switch {
	case av.S != nil:
		return "S:" + keyPartEscaper.Replace(*av.S)
	case av.N != nil:
		return "N:" + canonicalNumber(*av.N)
	case av.B != nil:
		return "B:" + hex.EncodeToString(av.B)
	default:
		return "NULL:" + uuid.New().String()
	}
}

// emptyValueKind returns "string" or "binary" when av is an empty value of
// that type, which no key attribute may hold, and "" otherwise.
func emptyValueKind(av *AttributeValue) string {
	switch {
	case av.S != nil && *av.S == "":
		return "string"
	case av.B != nil && len(av.B) == 0:
		return "binary"
	default:
		return ""
	}
}

// secondaryIndex is what a global or local index of a table is made of.
type secondaryIndex struct {
	name       string
	keySchema  []KeySchemaElement
	projection Projection
	global     bool
}

// secondaryIndexes returns the table's global indexes followed by its local ones.
func secondaryIndexes(table *Table) []secondaryIndex {
	indexes := make([]secondaryIndex, 0, len(table.GlobalSecondaryIndexes)+len(table.LocalSecondaryIndexes))

	for i := range table.GlobalSecondaryIndexes {
		gsi := &table.GlobalSecondaryIndexes[i]
		indexes = append(indexes, secondaryIndex{gsi.IndexName, gsi.KeySchema, gsi.Projection, true})
	}

	for i := range table.LocalSecondaryIndexes {
		lsi := &table.LocalSecondaryIndexes[i]
		indexes = append(indexes, secondaryIndex{lsi.IndexName, lsi.KeySchema, lsi.Projection, false})
	}

	return indexes
}

// secondaryIndexesByName returns the table's indexes in the order of their
// names, the order in which DynamoDB picks the one a refusal names.
func secondaryIndexesByName(table *Table) []secondaryIndex {
	indexes := secondaryIndexes(table)
	slices.SortFunc(indexes, func(a, b secondaryIndex) int { return strings.Compare(a.name, b.name) })

	return indexes
}

// indexKeyTypeMismatch returns the message that names the first index key of
// item whose value is not of the type the table defines for it, or "". An
// attribute without a definition takes any type.
func indexKeyTypeMismatch(table *Table, item Item) string {
	types := keyAttributeTypes(table)

	for _, index := range secondaryIndexesByName(table) {
		for _, ks := range index.keySchema {
			av, ok := item[ks.AttributeName]
			want := types[ks.AttributeName]

			if ok && want != "" && !matchesKeyAttributeType(av, want) {
				return fmt.Sprintf(msgIndexKeyType, ks.AttributeName, want, attributeTypeDescriptor(&av), index.name)
			}
		}
	}

	return ""
}

// validateIndexKeyValues rejects an item with an empty value in a secondary
// index key. An item may leave an index key attribute out.
func validateIndexKeyValues(table *Table, item Item) error {
	for _, index := range secondaryIndexesByName(table) {
		for _, ks := range index.keySchema {
			av, ok := item[ks.AttributeName]
			if !ok {
				continue
			}

			if kind := emptyValueKind(&av); kind != "" {
				return newValidationException(fmt.Sprintf(msgEmptyIndexKey, kind, index.name, ks.AttributeName))
			}
		}
	}

	return nil
}

// validateUpdatedIndexKeys rejects an update expression that leaves a secondary
// index key of updated with a value of another type, or that gave one an empty
// value.
//
// Empty values are checked only in the attributes the expression names, so an
// item saved with one by an earlier version can still be updated. A type is
// checked in every index key, as DynamoDB does: such an item has to be
// repaired by the update that touches it.
func validateUpdatedIndexKeys(table *Table, updated Item, updateExpr string, exprNames map[string]string) error {
	indexKeys := make(map[string]bool)

	for _, index := range secondaryIndexes(table) {
		for _, ks := range index.keySchema {
			indexKeys[ks.AttributeName] = true
		}
	}

	clauses, err := parseUpdateClauses(updateExpr)
	if err != nil {
		return err
	}

	if mismatch := indexKeyTypeMismatch(table, updated); mismatch != "" && len(clauses) > 0 {
		return &indexKeyTypeError{refusal: newValidationException(msgUpdatedIndexKeyType), mismatch: mismatch}
	}

	for _, clause := range clauses {
		actions, err := parseUpdateActions(clause, exprNames)
		if err != nil {
			return err
		}

		for _, action := range actions {
			name := action.path[0].name

			av, ok := updated[name]
			if !ok || !indexKeys[name] {
				continue
			}

			if kind := emptyValueKind(&av); kind != "" {
				return newValidationException(fmt.Sprintf(msgEmptyUpdatedIndexKey, kind))
			}
		}
	}

	return nil
}

// UnmarshalJSON reads saved items, keeping those whose names are repeated.
//
// Earlier versions used the bytes of a binary key as the name, and JSON writes
// each invalid byte as U+FFFD, so different items can be saved under one name.
func (im *itemMap) UnmarshalJSON(data []byte) error {
	dec := json.NewDecoder(bytes.NewReader(data))

	// The opening brace, or a null in place of the object.
	opening, err := dec.Token()
	if err != nil {
		return fmt.Errorf("failed to read items: %w", err)
	}

	// Anything else would read as no items and be saved over them.
	if opening != nil && opening != json.Delim('{') {
		return errors.New("items are not a JSON object")
	}

	items := make(itemMap)
	// Counted per name, because a snapshot can repeat one name many times.
	repeats := make(map[string]int)

	for dec.More() {
		token, err := dec.Token()
		if err != nil {
			return fmt.Errorf("failed to read item name: %w", err)
		}

		name, ok := token.(string)
		if !ok {
			return fmt.Errorf("item name %v is not a string", token)
		}

		var item Item
		if err := dec.Decode(&item); err != nil {
			return fmt.Errorf("failed to read item %q: %w", name, err)
		}

		if _, taken := items[name]; taken {
			repeats[name]++
			name += repeatedNameMark + strconv.Itoa(repeats[name])
		}

		items[name] = item
	}

	*im = items

	return nil
}

// rekeyLoadedItems moves every loaded item to the storage key of this version,
// so that a snapshot saved by an earlier version stays readable, and records
// the items that this drops. It fails for a table or backup that lacks the
// definition its items are keyed by.
func (m *MemoryStorage) rekeyLoadedItems() error {
	for name, td := range m.Tables {
		if td == nil || td.Table == nil {
			return fmt.Errorf("table %q has no definition", name)
		}

		var dropped []Item

		td.Items, dropped = m.rekeyItems(td.Table, td.Items)

		for _, item := range dropped {
			m.dropped = append(m.dropped, droppedItem{table: td.Table.Name, item: item})
		}
	}

	for arn, backup := range m.Backups {
		if backup == nil || backup.Source == nil {
			return fmt.Errorf("backup %q has no source table", arn)
		}

		var dropped []Item

		backup.Items, dropped = m.rekeyItems(backup.Source, backup.Items)
		backup.Source.ItemCount = int64(len(backup.Items))

		for _, item := range dropped {
			m.dropped = append(m.dropped, droppedItem{table: backup.Source.Name, backup: backup, item: item})
		}
	}

	return nil
}

// rekeyItems returns the items under keys computed from their own attributes.
//
// Items that turn out to share a primary key, which DynamoDB cannot hold, are
// reduced to one: the first in the order of the saved names whose key numbers
// were saved as DynamoDB returns them, otherwise the first of all. The others
// are returned as dropped.
func (m *MemoryStorage) rekeyItems(table *Table, loaded itemMap) (itemMap, []Item) {
	items := make(itemMap, len(loaded))

	var dropped []Item

	// Whether the item kept under a key had its numbers spelled that way.
	canonical := make(map[string]bool)

	for _, name := range slices.Sorted(maps.Keys(loaded)) {
		item := loaded[name]

		key, spelled := name, false
		if hasPrimaryKey(table, item) {
			key, spelled = m.serializeKey(table, item), spelledCanonically(table, name, item)
		}

		kept, taken := items[key]
		if !taken {
			items[key], canonical[key] = item, spelled

			continue
		}

		if spelled && !canonical[key] {
			items[key], canonical[key], item = item, true, kept
		}

		dropped = append(dropped, item)
	}

	return items, dropped
}

// spelledCanonically reports whether name, the name an item was saved under,
// spells every number of its primary key as DynamoDB returns it.
//
// The item's own numbers are already canonical, having been decoded. Only the
// numbers are compared, because earlier versions wrote the other parts of a name
// differently.
func spelledCanonically(table *Table, name string, item Item) bool {
	name, _, _ = strings.Cut(name, repeatedNameMark)

	for i, ks := range table.KeySchema {
		av := item[ks.AttributeName]
		if av.N == nil {
			continue
		}

		// A number holds no separator, so the separator or an end of the
		// name bounds its whole spelling.
		part := "N:" + *av.N

		var found bool
		if i == 0 {
			found = name == part || strings.HasPrefix(name, part+keyPartSeparator)
		} else {
			found = strings.HasSuffix(name, keyPartSeparator+part)
		}

		if !found {
			return false
		}
	}

	return true
}

// hasPrimaryKey reports whether the item holds a string, number or binary value
// for every attribute of the table's key schema.
func hasPrimaryKey(table *Table, item Item) bool {
	for _, ks := range table.KeySchema {
		av, ok := item[ks.AttributeName]
		if !ok || (av.S == nil && av.N == nil && av.B == nil) {
			return false
		}
	}

	return true
}
