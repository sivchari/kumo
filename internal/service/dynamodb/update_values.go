package dynamodb

import (
	"bytes"
	"math/big"
	"slices"
	"sort"
)

// applyUpdateExpression applies an update expression to an item.
// Supports SET, ADD, DELETE, and REMOVE clauses. A malformed expression, or one
// that cannot be evaluated against the item, is a ValidationException; the
// item passed in is never modified.
func (m *MemoryStorage) applyUpdateExpression(item Item, updateExpr string, exprNames map[string]string, exprValues map[string]AttributeValue) (Item, error) {
	clauses, err := parseUpdateClauses(updateExpr)
	if err != nil {
		return nil, err
	}

	// Work on a copy so that a clause that fails halfway leaves the stored item
	// as it was. SET operands read from a second copy, the item before the
	// update.
	source := m.copyItem(item)
	item = m.copyItem(item)

	for _, clause := range clauses {
		actions, err := parseUpdateActions(clause, exprNames)
		if err != nil {
			return nil, err
		}

		switch clause.action {
		case updateActionSet:
			err = applySetActions(item, source, actions, exprValues)
		case updateActionAdd:
			err = applyAddActions(item, actions, exprValues)
		case updateActionDel:
			err = applyDeleteActions(item, actions, exprValues)
		case updateActionRem:
			applyRemoveActions(item, actions)
		}

		if err != nil {
			return nil, err
		}
	}

	return item, nil
}

func (m *MemoryStorage) applyValidatedUpdateExpression(table *Table, item Item, updateExpr string, exprNames map[string]string, exprValues map[string]AttributeValue) (Item, error) {
	if err := validateUpdateExpressionDoesNotTouchKeys(updateExpr, exprNames, table.KeySchema); err != nil {
		return nil, err
	}

	updated, err := m.applyUpdateExpression(item, updateExpr, exprNames, exprValues)
	if err != nil {
		return nil, err
	}

	if err := validateUpdatedIndexKeys(table, updated, updateExpr, exprNames); err != nil {
		return nil, err
	}

	return updated, nil
}

// validateUpdateExpressionDoesNotTouchKeys rejects an update expression that is
// malformed or that modifies a key attribute.
func validateUpdateExpressionDoesNotTouchKeys(updateExpr string, exprNames map[string]string, keySchema []KeySchemaElement) error {
	if updateExpr == "" {
		return nil
	}

	clauses, err := parseUpdateClauses(updateExpr)
	if err != nil {
		return err
	}

	keyNames := make(map[string]struct{}, len(keySchema))
	for _, key := range keySchema {
		keyNames[key.AttributeName] = struct{}{}
	}

	for _, clause := range clauses {
		actions, err := parseUpdateActions(clause, exprNames)
		if err != nil {
			return err
		}

		for _, action := range actions {
			attrName := action.path[0].name
			if _, ok := keyNames[attrName]; ok {
				return &TableError{
					Code:    errCodeValidation,
					Message: "One or more parameter values were invalid: Cannot update key attribute " + attrName,
				}
			}
		}
	}

	return nil
}

// msgUndefinedValue starts the refusal of a value that an expression uses and
// the request does not define.
const msgUndefinedValue = "An expression attribute value used in expression is not defined; attribute value: "

// lookupValuePlaceholder returns the expression attribute value for name, which
// an update expression uses.
func lookupValuePlaceholder(name string, exprValues map[string]AttributeValue) (AttributeValue, error) {
	val, ok := exprValues[name]
	if !ok {
		return AttributeValue{}, newValidationException(updateExpressionPrefix + msgUndefinedValue + name)
	}

	return val, nil
}

// attributeTypeDescriptor returns the DynamoDB type descriptor (S, N, M, ...)
// of av, or "" when av has no type set.
func attributeTypeDescriptor(av *AttributeValue) string {
	for _, typ := range attributeTypeDescriptors {
		if matchesAttributeType(*av, typ) {
			return typ
		}
	}

	return ""
}

// addAttributeValue merges a new value into an existing attribute for the ADD
// operation. A sum that DynamoDB cannot store is a ValidationException.
func addAttributeValue(existing *AttributeValue, exists bool, val *AttributeValue) (AttributeValue, error) {
	switch {
	case val.N != nil:
		if !exists || existing.N == nil {
			return *val, nil
		}

		result, err := addNumbers(*existing.N, *val.N)
		if err != nil {
			return AttributeValue{}, err
		}

		return AttributeValue{N: &result}, nil

	case len(val.SS) > 0:
		if !exists || len(existing.SS) == 0 {
			return *val, nil
		}

		return AttributeValue{SS: mergeStringSet(existing.SS, val.SS)}, nil

	case len(val.NS) > 0:
		if !exists || len(existing.NS) == 0 {
			return *val, nil
		}

		return AttributeValue{NS: mergeStringSet(existing.NS, val.NS)}, nil

	case len(val.BS) > 0:
		if !exists || len(existing.BS) == 0 {
			return *val, nil
		}

		added := subtractBinarySet(val.BS, existing.BS)

		return AttributeValue{BS: append(existing.BS, added...)}, nil

	default:
		return *val, nil
	}
}

// addNumbers adds two DynamoDB number strings.
func addNumbers(a, b string) (string, error) {
	x, okA := parseNumber(a)
	y, okB := parseNumber(b)

	if !okA || !okB {
		return a, nil
	}

	return storedNumber(new(big.Rat).Add(x, y))
}

// mergeStringSet merges two string slices, removing duplicates.
func mergeStringSet(existing, additions []string) []string {
	set := make(map[string]struct{}, len(existing))
	for _, v := range existing {
		set[v] = struct{}{}
	}

	for _, v := range additions {
		set[v] = struct{}{}
	}

	result := make([]string, 0, len(set))
	for v := range set {
		result = append(result, v)
	}

	sort.Strings(result)

	return result
}

// subtractStringSet removes elements in removals from existing.
func subtractStringSet(existing, removals []string) []string {
	remove := make(map[string]struct{}, len(removals))
	for _, v := range removals {
		remove[v] = struct{}{}
	}

	var result []string

	for _, v := range existing {
		if _, ok := remove[v]; !ok {
			result = append(result, v)
		}
	}

	return result
}

// subtractBinarySet returns the elements of existing that are not in removals.
func subtractBinarySet(existing, removals [][]byte) [][]byte {
	var result [][]byte

	for _, v := range existing {
		if !slices.ContainsFunc(removals, func(r []byte) bool { return bytes.Equal(r, v) }) {
			result = append(result, v)
		}
	}

	return result
}
