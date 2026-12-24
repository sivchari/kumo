package dynamodb

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"

	"github.com/google/uuid"
)

// keyPartSeparator joins the hash and range parts of a storage key.
const keyPartSeparator = "|"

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

// UnmarshalJSON reads saved items, keeping those whose names are repeated.
//
// Earlier versions used the bytes of a binary key as the name, and JSON writes
// each invalid byte as U+FFFD, so different items can be saved under one name.
func (im *itemMap) UnmarshalJSON(data []byte) error {
	dec := json.NewDecoder(bytes.NewReader(data))

	// The opening brace.
	if _, err := dec.Token(); err != nil {
		return fmt.Errorf("failed to read items: %w", err)
	}

	items := make(itemMap)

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

		for _, taken := items[name]; taken; _, taken = items[name] {
			name += "\x00"
		}

		items[name] = item
	}

	*im = items

	return nil
}

// rekeyLoadedItems moves every loaded item to the storage key of this version,
// so that a snapshot saved by an earlier version stays readable.
func (m *MemoryStorage) rekeyLoadedItems() {
	for _, td := range m.Tables {
		td.Items = m.rekeyItems(td.Table, td.Items)
	}

	for _, backup := range m.Backups {
		backup.Items = m.rekeyItems(backup.Source, backup.Items)
		backup.Source.ItemCount = int64(len(backup.Items))
	}
}

// rekeyItems returns the items under keys computed from their own attributes.
//
// Items that turn out to share a primary key, which DynamoDB cannot hold, are
// reduced to one: the item already saved under that key, otherwise the first in
// the order of the saved names. The others are logged so they can be written
// again.
func (m *MemoryStorage) rekeyItems(table *Table, loaded itemMap) itemMap {
	items := make(itemMap, len(loaded))

	for _, name := range slices.Sorted(maps.Keys(loaded)) {
		item := loaded[name]

		key := name
		if hasPrimaryKey(table, item) {
			key = m.serializeKey(table, item)
		}

		kept, taken := items[key]
		if !taken {
			items[key] = item

			continue
		}

		if name == key {
			items[key], item = item, kept
		}

		logDroppedItem(table.Name, item)
	}

	return items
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

// logDroppedItem reports a saved item that could not be loaded, in the
// DynamoDB JSON that PutItem accepts.
func logDroppedItem(tableName string, item Item) {
	data, err := json.Marshal(item)
	if err != nil {
		data = []byte(err.Error())
	}

	slog.Warn("dynamodb: dropped a saved item because another one has the same primary key",
		"table", tableName, "item", string(data))
}
