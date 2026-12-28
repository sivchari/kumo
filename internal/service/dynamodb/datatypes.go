package dynamodb

import (
	"cmp"
	"maps"
	"slices"
)

// msgSeveralDatatypes is the text DynamoDB was measured to answer for a value
// that states more than one datatype.
const msgSeveralDatatypes = "Supplied AttributeValue has more than one datatypes set, " +
	"must contain exactly one of the supported datatypes"

// valueHolder is a request that carries attribute values. datatypeFault returns
// the refusal of a value with more than one datatype, or "" if there is none.
//
// The check belongs to requests and not to AttributeValue.UnmarshalJSON, which
// also loads snapshots that may hold such values.
type valueHolder interface {
	datatypeFault() string
}

func (r *PutItemRequest) datatypeFault() string {
	return cmp.Or(itemsFault(r.Item), expectedFault(r.Expected), placeholdersFault(r.ExpressionAttributeValues))
}

func (r *GetItemRequest) datatypeFault() string {
	return itemsFault(r.Key)
}

func (r *DeleteItemRequest) datatypeFault() string {
	return cmp.Or(itemsFault(r.Key), expectedFault(r.Expected), placeholdersFault(r.ExpressionAttributeValues))
}

func (r *UpdateItemRequest) datatypeFault() string {
	for name := range r.AttributeUpdates {
		if update := r.AttributeUpdates[name]; hasSeveralDatatypes(&update.Value) {
			return msgSeveralDatatypes
		}
	}

	return cmp.Or(itemsFault(r.Key), expectedFault(r.Expected), placeholdersFault(r.ExpressionAttributeValues))
}

func (r *QueryRequest) datatypeFault() string {
	return cmp.Or(itemsFault(r.ExclusiveStartKey), conditionsFault(r.KeyConditions), conditionsFault(r.QueryFilter),
		placeholdersFault(r.ExpressionAttributeValues))
}

func (r *ScanRequest) datatypeFault() string {
	return cmp.Or(itemsFault(r.ExclusiveStartKey), conditionsFault(r.ScanFilter),
		placeholdersFault(r.ExpressionAttributeValues))
}

func (r *BatchGetItemRequest) datatypeFault() string {
	for _, table := range r.RequestItems {
		if fault := itemsFault(table.Keys...); fault != "" {
			return fault
		}
	}

	return ""
}

func (r *BatchWriteItemRequest) datatypeFault() string {
	for _, writes := range r.RequestItems {
		for _, write := range writes {
			if put := write.PutRequest; put != nil && itemsFault(put.Item) != "" {
				return msgSeveralDatatypes
			}

			if del := write.DeleteRequest; del != nil && itemsFault(del.Key) != "" {
				return msgSeveralDatatypes
			}
		}
	}

	return ""
}

func (r *TransactGetItemsRequest) datatypeFault() string {
	for _, item := range r.TransactItems {
		if item.Get != nil && itemsFault(item.Get.Key) != "" {
			return msgSeveralDatatypes
		}
	}

	return ""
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
		return cmp.Or(itemsFault(w.Put.Item),
			conditionValuesFault(w.Put.ConditionExpression, w.Put.ExpressionAttributeValues))
	case w.Delete != nil:
		return cmp.Or(itemsFault(w.Delete.Key),
			conditionValuesFault(w.Delete.ConditionExpression, w.Delete.ExpressionAttributeValues))
	case w.Update != nil:
		return cmp.Or(itemsFault(w.Update.Key), placeholdersFault(w.Update.ExpressionAttributeValues))
	case w.ConditionCheck != nil:
		return cmp.Or(itemsFault(w.ConditionCheck.Key), placeholdersFault(w.ConditionCheck.ExpressionAttributeValues))
	}

	return ""
}

func conditionValuesFault(condition string, values map[string]AttributeValue) string {
	if condition == "" {
		return ""
	}

	return placeholdersFault(values)
}

func itemsFault(items ...Item) string {
	for _, item := range items {
		for name := range item {
			if value := item[name]; hasSeveralDatatypes(&value) {
				return msgSeveralDatatypes
			}
		}
	}

	return ""
}

// placeholdersFault names the first faulty expression attribute value.
func placeholdersFault(values map[string]AttributeValue) string {
	for _, name := range slices.Sorted(maps.Keys(values)) {
		if value := values[name]; hasSeveralDatatypes(&value) {
			return "ExpressionAttributeValues contains invalid value: " + msgSeveralDatatypes + " for key " + name
		}
	}

	return ""
}

// expectedFault leaves an AttributeValueList without a ComparisonOperator alone:
// DynamoDB refuses the missing operator first.
func expectedFault(expected map[string]ExpectedAttributeValue) string {
	for _, condition := range expected {
		if hasSeveralDatatypes(condition.Value) ||
			condition.ComparisonOperator != "" && listFault(condition.AttributeValueList) {
			return msgSeveralDatatypes
		}
	}

	return ""
}

func conditionsFault(conditions map[string]KeyCondition) string {
	for _, condition := range conditions {
		if listFault(condition.AttributeValueList) {
			return msgSeveralDatatypes
		}
	}

	return ""
}

func listFault(values []AttributeValue) bool {
	return slices.ContainsFunc(values, func(value AttributeValue) bool { return hasSeveralDatatypes(&value) })
}

// hasSeveralDatatypes reports whether value, or one inside it, states more than
// one datatype. A null payload states none.
func hasSeveralDatatypes(value *AttributeValue) bool {
	if value == nil {
		return false
	}

	stated := 0

	for _, present := range [...]bool{
		value.S != nil, value.N != nil, value.B != nil, value.SS != nil, value.NS != nil,
		value.BS != nil, value.M != nil, value.L != nil, value.NULL != nil, value.BOOL != nil,
	} {
		if present {
			stated++
		}
	}

	if stated > 1 {
		return true
	}

	for _, member := range value.M {
		if hasSeveralDatatypes(member) {
			return true
		}
	}

	return slices.ContainsFunc(value.L, hasSeveralDatatypes)
}
