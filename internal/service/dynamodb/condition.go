package dynamodb

import (
	"bytes"
	"maps"
	"slices"
	"strings"
)

// ConditionInput holds the parameters for evaluating a condition expression.
type ConditionInput struct {
	Expression string
	ExprNames  map[string]string
	ExprValues map[string]AttributeValue
	// ReturnValuesOnConditionCheckFailure is the write request's option of the
	// same name; ALL_OLD returns the existing item when the condition fails.
	ReturnValuesOnConditionCheckFailure string
	// KeepMissing leaves a missing item missing: an update of AttributeUpdates
	// that can store no attribute creates none.
	KeepMissing bool
}

// evaluateCondition evaluates a condition expression against an item.
// Returns true if the condition is satisfied or the expression is empty.
func evaluateCondition(item Item, cond ConditionInput) (bool, error) {
	if cond.Expression == "" {
		return true, nil
	}

	clause, err := parseCondition(cond)
	if err != nil {
		return false, err
	}

	return clause.matches(item), nil
}

// matchesAttributeType reports whether the attribute value is of the given
// DynamoDB type descriptor.
//
//nolint:gocritic // hugeParam: AttributeValue passed by value intentionally.
func matchesAttributeType(av AttributeValue, typ string) bool {
	switch typ {
	case "S":
		return av.S != nil
	case "N":
		return av.N != nil
	case "B":
		return av.B != nil
	case "SS":
		return av.SS != nil
	case "NS":
		return av.NS != nil
	case "BS":
		return av.BS != nil
	case "M":
		return av.M != nil
	case "L":
		return av.L != nil
	case typeNull:
		return av.NULL != nil
	case typeBool:
		return av.BOOL != nil
	default:
		return false
	}
}

// evalContains evaluates the contains function for various types.
//
//nolint:gocritic // hugeParam: AttributeValue passed by value intentionally.
func evalContains(av AttributeValue, operand AttributeValue) bool {
	if av.S != nil && operand.S != nil {
		return strings.Contains(*av.S, *operand.S)
	}

	if av.B != nil && operand.B != nil {
		return bytes.Contains(av.B, operand.B)
	}

	if av.SS != nil && operand.S != nil {
		for _, s := range av.SS {
			if s == *operand.S {
				return true
			}
		}

		return false
	}

	if av.NS != nil && operand.N != nil {
		return slices.ContainsFunc(av.NS, func(n string) bool {
			return compareAttributeValues(AttributeValue{N: &n}, operand, "=")
		})
	}

	if av.BS != nil && operand.B != nil {
		return slices.ContainsFunc(av.BS, func(b []byte) bool { return bytes.Equal(b, operand.B) })
	}

	return slices.ContainsFunc(av.L, func(elem *AttributeValue) bool {
		return elem != nil && compareAttributeValues(*elem, operand, "=")
	})
}

// attributeSize returns the size of an attribute value.
//
//nolint:gocritic // hugeParam: AttributeValue passed by value intentionally.
func attributeSize(av AttributeValue) int {
	switch {
	case av.S != nil:
		return len(*av.S)
	case av.N != nil:
		return len(*av.N)
	case av.B != nil:
		return len(av.B)
	case av.SS != nil:
		return len(av.SS)
	case av.NS != nil:
		return len(av.NS)
	case av.BS != nil:
		return len(av.BS)
	case av.L != nil:
		return len(av.L)
	case av.M != nil:
		return len(av.M)
	default:
		return 0
	}
}

// compareAttributeValues compares two attribute values using the given
// operator. Strings, numbers and binary are ordered; every other type supports
// only = and <>, and values of different types are never equal.
//
//nolint:gocritic // hugeParam: AttributeValue passed by value for comparison.
func compareAttributeValues(a, b AttributeValue, op string) bool {
	switch {
	case a.S != nil && b.S != nil:
		return satisfiesOrder(strings.Compare(*a.S, *b.S), op)
	case a.N != nil && b.N != nil:
		if order, ok := compareNumbers(*a.N, *b.N); ok {
			return satisfiesOrder(order, op)
		}

		return equalityOnly(*a.N == *b.N, op)
	case a.B != nil && b.B != nil:
		return satisfiesOrder(bytes.Compare(a.B, b.B), op)
	case a.BOOL != nil && b.BOOL != nil:
		return equalityOnly(*a.BOOL == *b.BOOL, op)
	case a.NULL != nil && b.NULL != nil:
		return equalityOnly(*a.NULL == *b.NULL, op)
	}

	if equal, ok := collectionsEqual(a, b); ok {
		return equalityOnly(equal, op)
	}

	return op == "<>"
}

// satisfiesOrder reports whether order, the result of a three-way compare,
// satisfies op.
func satisfiesOrder(order int, op string) bool {
	switch op {
	case "=":
		return order == 0
	case "<>":
		return order != 0
	case "<":
		return order < 0
	case "<=":
		return order <= 0
	case ">":
		return order > 0
	case ">=":
		return order >= 0
	default:
		return false
	}
}

// equalityOnly evaluates the only operators DynamoDB allows for unordered
// types: equality and inequality. Any other operator is false.
func equalityOnly(equal bool, op string) bool {
	switch op {
	case "=":
		return equal
	case "<>":
		return !equal
	default:
		return false
	}
}

// compareNumbers compares two DynamoDB numbers exactly, since they carry up to
// 38 digits of precision. ok is false if either is not a valid number.
func compareNumbers(a, b string) (order int, ok bool) {
	x, okA := parseNumber(a)
	y, okB := parseNumber(b)

	if !okA || !okB {
		return 0, false
	}

	return x.Cmp(y), true
}

// numberKey returns a canonical form of n, so numbers equal by value share a
// key; an invalid number is its own key.
func numberKey(n string) string {
	r, ok := parseNumber(n)
	if !ok {
		return n
	}

	return r.RatString()
}

// collectionsEqual compares a and b when both are the same set, list or map
// type, reporting ok false otherwise. Sets ignore order; lists do not.
//
//nolint:gocritic // hugeParam: AttributeValue passed by value for comparison.
func collectionsEqual(a, b AttributeValue) (equal, ok bool) {
	switch {
	case a.SS != nil && b.SS != nil:
		return sameSet(a.SS, b.SS, func(s string) string { return s }), true
	case a.NS != nil && b.NS != nil:
		return sameSet(a.NS, b.NS, numberKey), true
	case a.BS != nil && b.BS != nil:
		return sameSet(a.BS, b.BS, func(b []byte) string { return string(b) }), true
	case a.L != nil && b.L != nil:
		return slices.EqualFunc(a.L, b.L, elementsEqual), true
	case a.M != nil && b.M != nil:
		return maps.EqualFunc(a.M, b.M, elementsEqual), true
	default:
		return false, false
	}
}

func elementsEqual(a, b *AttributeValue) bool {
	return a != nil && b != nil && compareAttributeValues(*a, *b, "=")
}

// sameSet reports whether the sets a and b hold the same elements, comparing
// them by key. Sets have no duplicates, so equal lengths and every element of
// b being in a means equal.
func sameSet[T any](a, b []T, key func(T) string) bool {
	if len(a) != len(b) {
		return false
	}

	keys := make(map[string]struct{}, len(a))
	for _, v := range a {
		keys[key(v)] = struct{}{}
	}

	for _, v := range b {
		if _, ok := keys[key(v)]; !ok {
			return false
		}
	}

	return true
}
