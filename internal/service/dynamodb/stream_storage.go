package dynamodb

import (
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/streams"
)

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
