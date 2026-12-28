package dynamodb

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
)

// The texts DynamoDB was measured to answer for a value that does not state
// exactly one datatype.
const (
	msgNoDatatype = "Supplied AttributeValue is empty, " +
		"must contain exactly one of the supported datatypes"
	msgSeveralDatatypes = "Supplied AttributeValue has more than one datatypes set, " +
		"must contain exactly one of the supported datatypes"
	msgNullValue = "The supplied Item contains a null AttributeValue"
)

// descriptors are the names under which an AttributeValue states its datatype.
var descriptors = [...]string{"S", "N", "B", "SS", "NS", "BS", "M", "L", typeNull, typeBool}

// valueHolder is a request that carries attribute values. datatypeFault returns
// the refusal of a value that does not state exactly one datatype, or "" if
// there is none.
//
// The check belongs to requests and not to AttributeValue.UnmarshalJSON, which
// also loads snapshots that may hold such values.
type valueHolder interface {
	datatypeFault() string
}

// valueFaults holds the refusals that some values earn. A JSON null comes ahead
// of a wrong count of datatypes, as DynamoDB answers a list that holds both.
type valueFaults struct {
	null, count string
}

func (f valueFaults) join(other valueFaults) valueFaults {
	return valueFaults{cmp.Or(f.null, other.null), cmp.Or(f.count, other.count)}
}

func (f valueFaults) text() string {
	return cmp.Or(f.null, f.count)
}

func (r *PutItemRequest) datatypeFault() string {
	return cmp.Or(itemFaults(r.Item).join(expectedFaults(r.Expected)).text(),
		placeholdersFault(r.ExpressionAttributeValues))
}

func (r *GetItemRequest) datatypeFault() string {
	return itemFaults(r.Key).text()
}

func (r *DeleteItemRequest) datatypeFault() string {
	return cmp.Or(itemFaults(r.Key).join(expectedFaults(r.Expected)).text(),
		placeholdersFault(r.ExpressionAttributeValues))
}

func (r *UpdateItemRequest) datatypeFault() string {
	faults := itemFaults(r.Key).join(expectedFaults(r.Expected))

	for _, name := range slices.Sorted(maps.Keys(r.AttributeUpdates)) {
		// An action may leave its value out, or send null for it.
		update := r.AttributeUpdates[name]
		if value := &update.Value; value.sentUntyped || value.statedTypes() > 0 {
			faults = faults.join(faultsOf("", value))
		}
	}

	return cmp.Or(faults.text(), placeholdersFault(r.ExpressionAttributeValues))
}

func (r *QueryRequest) datatypeFault() string {
	return cmp.Or(startKeyFault(r.ExclusiveStartKey),
		conditionFaults(r.KeyConditions).join(conditionFaults(r.QueryFilter)).text(),
		placeholdersFault(r.ExpressionAttributeValues))
}

func (r *ScanRequest) datatypeFault() string {
	return cmp.Or(startKeyFault(r.ExclusiveStartKey), conditionFaults(r.ScanFilter).text(),
		placeholdersFault(r.ExpressionAttributeValues))
}

func (r *BatchGetItemRequest) datatypeFault() string {
	var faults valueFaults

	for _, table := range slices.Sorted(maps.Keys(r.RequestItems)) {
		faults = faults.join(itemFaults(r.RequestItems[table].Keys...))
	}

	return faults.text()
}

func (r *BatchWriteItemRequest) datatypeFault() string {
	var faults valueFaults

	for _, table := range slices.Sorted(maps.Keys(r.RequestItems)) {
		for _, write := range r.RequestItems[table] {
			if put := write.PutRequest; put != nil {
				faults = faults.join(itemFaults(put.Item))
			}

			if del := write.DeleteRequest; del != nil {
				faults = faults.join(itemFaults(del.Key))
			}
		}
	}

	return faults.text()
}

func (r *TransactGetItemsRequest) datatypeFault() string {
	var faults valueFaults

	for _, item := range r.TransactItems {
		if item.Get != nil {
			faults = faults.join(itemFaults(item.Get.Key))
		}
	}

	return faults.text()
}

func (r *TransactWriteItemsRequest) datatypeFault() string {
	for _, item := range r.TransactItems {
		if fault := item.datatypeFault(); fault != "" {
			return fault
		}
	}

	return ""
}

// datatypeFault leaves the values of a Put or Delete without a condition alone,
// because DynamoDB does not read them.
func (w *TransactWriteItem) datatypeFault() string {
	switch {
	case w.Put != nil:
		return cmp.Or(itemFaults(w.Put.Item).text(),
			conditionValuesFault(w.Put.ConditionExpression, w.Put.ExpressionAttributeValues))
	case w.Delete != nil:
		return cmp.Or(itemFaults(w.Delete.Key).text(),
			conditionValuesFault(w.Delete.ConditionExpression, w.Delete.ExpressionAttributeValues))
	case w.Update != nil:
		return cmp.Or(itemFaults(w.Update.Key).text(), placeholdersFault(w.Update.ExpressionAttributeValues))
	case w.ConditionCheck != nil:
		return cmp.Or(itemFaults(w.ConditionCheck.Key).text(),
			placeholdersFault(w.ConditionCheck.ExpressionAttributeValues))
	}

	return ""
}

func conditionValuesFault(condition string, values map[string]AttributeValue) string {
	if condition == "" {
		return ""
	}

	return placeholdersFault(values)
}

// placeholdersFault names the first faulty expression attribute value.
func placeholdersFault(values map[string]AttributeValue) string {
	for _, name := range slices.Sorted(maps.Keys(values)) {
		value := values[name]
		if fault := faultsOf("", &value).text(); fault != "" {
			return "ExpressionAttributeValues contains invalid value: " + fault + " for key " + name
		}
	}

	return ""
}

func startKeyFault(key Item) string {
	fault := itemFaults(key).text()
	if fault == "" {
		return ""
	}

	return "The provided starting key is invalid: " + fault
}

// expectedFaults leaves an AttributeValueList without a ComparisonOperator
// alone: DynamoDB refuses the missing operator first.
func expectedFaults(expected map[string]ExpectedAttributeValue) valueFaults {
	var faults valueFaults

	for _, name := range slices.Sorted(maps.Keys(expected)) {
		condition := expected[name]
		if condition.Value != nil {
			faults = faults.join(faultsOf("", condition.Value))
		}

		if condition.ComparisonOperator != "" {
			faults = faults.join(listFaults(condition.AttributeValueList))
		}
	}

	return faults
}

func conditionFaults(conditions map[string]KeyCondition) valueFaults {
	var faults valueFaults

	for _, name := range slices.Sorted(maps.Keys(conditions)) {
		faults = faults.join(listFaults(conditions[name].AttributeValueList))
	}

	return faults
}

func listFaults(values []AttributeValue) valueFaults {
	var faults valueFaults

	for i := range values {
		faults = faults.join(faultsOf("", &values[i]))
	}

	return faults
}

// itemFaults returns the faults of the attributes of items, those of one item
// in the order of their names.
func itemFaults(items ...Item) valueFaults {
	var faults valueFaults

	for _, item := range items {
		for _, name := range slices.Sorted(maps.Keys(item)) {
			value := item[name]
			faults = faults.join(faultsOf(name, &value))
		}
	}

	return faults
}

// exactDescriptors returns the attribute value in data without the members that
// name a datatype in another letter case. DynamoDB takes them for unknown
// descriptors, while encoding/json would read them as the datatype. data is
// valid JSON and is returned as it is unless it has such a member.
func exactDescriptors(data []byte) ([]byte, error) {
	if !mayNameInAnotherCase(data) {
		return data, nil
	}

	var members map[string]json.RawMessage
	if err := json.Unmarshal(data, &members); err != nil {
		return nil, fmt.Errorf("attribute value: %w", err)
	}

	maps.DeleteFunc(members, func(name string, _ json.RawMessage) bool {
		return !slices.Contains(descriptors[:], name)
	})

	exact, err := json.Marshal(members)
	if err != nil {
		return nil, fmt.Errorf("attribute value: %w", err)
	}

	return exact, nil
}

// mayNameInAnotherCase reports whether a member of the object in data may name a
// datatype other than by its exact descriptor. It allocates nothing.
func mayNameInAnotherCase(data []byte) bool {
	depth := 0

	for i := 0; i < len(data); i++ {
		switch data[i] {
		case '{', '[':
			depth++
		case '}', ']':
			depth--
		case '"':
			end, escaped := stringEnd(data, i)
			if depth == 1 && namesMember(data[end+1:]) && (escaped || foldsToDescriptor(data[i+1:end])) {
				return true
			}

			i = end
		}
	}

	return false
}

// stringEnd returns where the string that opens at data[start] closes, and
// whether it has an escape.
func stringEnd(data []byte, start int) (int, bool) {
	escaped := false

	for i := start + 1; i < len(data); i++ {
		switch data[i] {
		case '\\':
			escaped = true
			i++
		case '"':
			return i, escaped
		}
	}

	return len(data) - 1, escaped
}

// namesMember reports whether rest, which follows a string, makes it the name of
// a member.
func namesMember(rest []byte) bool {
	rest = bytes.TrimLeft(rest, " \t\r\n")

	return len(rest) > 0 && rest[0] == ':'
}

// foldsToDescriptor reports whether name is a descriptor in another letter case,
// as encoding/json compares them.
func foldsToDescriptor(name []byte) bool {
	for _, descriptor := range descriptors {
		if string(name) != descriptor && bytes.EqualFold(name, []byte(descriptor)) {
			return true
		}
	}

	return false
}

// faultsOf returns the faults of value and of the values inside it. name is the
// attribute or map member that holds value, or "" for any other place.
func faultsOf(name string, value *AttributeValue) valueFaults {
	if value == nil || value.sentNull {
		if name != "" {
			return valueFaults{null: msgNullValue + ": " + name + " is null"}
		}

		return valueFaults{null: msgNullValue}
	}

	var faults valueFaults

	switch stated := value.statedTypes(); {
	case stated == 0:
		faults.count = msgNoDatatype
	case stated > 1:
		faults.count = msgSeveralDatatypes
	}

	for _, member := range slices.Sorted(maps.Keys(value.M)) {
		faults = faults.join(faultsOf(member, value.M[member]))
	}

	for _, element := range value.L {
		faults = faults.join(faultsOf("", element))
	}

	return faults
}
