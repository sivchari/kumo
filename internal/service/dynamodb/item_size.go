package dynamodb

import (
	"slices"
	"strings"
)

// The size limits of DynamoDB.
const (
	// maxItemSize is the largest item a table stores.
	maxItemSize = 400 << 10
	// maxPageSize is the size of read items at which Query and Scan end a page.
	maxPageSize = 1 << 20
	// maxBatchGetSize is the most item data one BatchGetItem returns.
	maxBatchGetSize = 16 << 20
)

// The refusals of an item larger than maxItemSize.
const (
	msgItemTooLarge        = "Item size has exceeded the maximum allowed size"
	msgUpdatedItemTooLarge = "Item size to update has exceeded the maximum allowed size"
)

// checkItemSize refuses a put of an item larger than maxItemSize.
func checkItemSize(item Item) error {
	if itemSize(item) > maxItemSize {
		return newValidationException(msgItemTooLarge)
	}

	return nil
}

// readSize returns how much of an item a Query of the index reads, which is what
// the index holds of it, or of the table when indexName is empty.
func readSize(table *Table, indexName string) func(Item) int64 {
	indexes := secondaryIndexes(table)

	at := slices.IndexFunc(indexes, func(index secondaryIndex) bool { return index.name == indexName })
	if at < 0 || indexes[at].projection.projectsAll() {
		return itemSize
	}

	held := indexes[at].heldAttributes(table.KeySchema)

	return func(item Item) int64 {
		var size int64

		for _, name := range held {
			if value, ok := item[name]; ok {
				size += int64(len(name)) + valueSize(&value)
			}
		}

		return size
	}
}

// itemSize returns the bytes DynamoDB counts for the attributes of an item: the
// name and the value of each.
func itemSize(item Item) int64 {
	var size int64

	for name := range item {
		value := item[name]
		size += int64(len(name)) + valueSize(&value)
	}

	return size
}

// valueSize returns the bytes DynamoDB counts for an attribute value.
func valueSize(v *AttributeValue) int64 {
	switch {
	case v.S != nil:
		return int64(len(*v.S))
	case v.N != nil:
		return numberSize(*v.N)
	case v.B != nil:
		return int64(len(v.B))
	case v.BOOL != nil, v.NULL != nil:
		return 1
	case v.M != nil, v.L != nil:
		return documentSize(v)
	default:
		return setSize(v)
	}
}

// numberSize counts a byte for every two significant digits, and one more.
func numberSize(n string) int64 {
	mantissa, _, _ := strings.Cut(strings.ToLower(n), "e")
	digits := strings.Trim(strings.NewReplacer("-", "", "+", "", ".", "").Replace(mantissa), "0")

	return int64((len(digits)+1)/2) + 1
}

// documentSize counts a list or map as 3 bytes, and a byte for each element in
// addition to the element.
func documentSize(v *AttributeValue) int64 {
	size := int64(3)

	for name, element := range v.M {
		size += 1 + int64(len(name)) + valueSize(element)
	}

	for _, element := range v.L {
		size += 1 + valueSize(element)
	}

	return size
}

// setSize adds up the elements of a string, number or binary set.
func setSize(v *AttributeValue) int64 {
	var size int64

	for _, s := range v.SS {
		size += int64(len(s))
	}

	for _, n := range v.NS {
		size += numberSize(n)
	}

	for _, b := range v.BS {
		size += int64(len(b))
	}

	return size
}
