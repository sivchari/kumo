package dynamodb

import (
	"math/big"
)

const msgIncorrectOperandType = "An operand in the update expression has an incorrect data type"

// msgListAppendOperandType is followed by the type that list_append was given.
const msgListAppendOperandType = updateExpressionPrefix +
	"Incorrect operand type for operator or function; operator or function: " + funcListAppend + ", operand type: "

// checkValueOperandTypes refuses a SET whose expression attribute values have
// types that its operators and functions cannot take. No item can make such an
// update apply.
func checkValueOperandTypes(updateExpr string, exprNames map[string]string, exprValues map[string]AttributeValue) error {
	if updateExpr == "" {
		return nil
	}

	clauses, err := parseUpdateClauses(updateExpr)
	if err != nil {
		return err
	}

	for _, clause := range clauses {
		if clause.action != updateActionSet {
			continue
		}

		actions, err := parseUpdateActions(clause, exprNames)
		if err != nil {
			return err
		}

		for _, action := range actions {
			if err := checkSetOperandTypes(&action.set, exprValues); err != nil {
				return err
			}
		}
	}

	return nil
}

// checkSetOperandTypes checks the value operands of one right-hand side of SET.
func checkSetOperandTypes(sv *setValue, exprValues map[string]AttributeValue) error {
	for _, op := range []*updateOperand{&sv.left, &sv.right} {
		if value, given := exprValues[op.name]; sv.op != "" && op.kind == operandValue && given && value.N == nil {
			return newValidationException(msgIncorrectOperandType)
		}

		if err := checkListAppendValues(op, exprValues); err != nil {
			return err
		}
	}

	return nil
}

// checkListAppendValues refuses a value that is not a list as an operand of a
// list_append in op.
func checkListAppendValues(op *updateOperand, exprValues map[string]AttributeValue) error {
	if op.kind != operandFunc || op.name != funcListAppend {
		return nil
	}

	for i := range op.args {
		arg := &op.args[i]
		if value, given := exprValues[arg.name]; arg.kind == operandValue && given && value.L == nil {
			return newValidationException(msgListAppendOperandType + attributeTypeDescriptor(&value))
		}

		if err := checkListAppendValues(arg, exprValues); err != nil {
			return err
		}
	}

	return nil
}

// applySetActions applies the SET actions to item. Operands are read from
// source, the item as it was before the update, so that "SET a = b, b = a"
// swaps the two attributes as it does in DynamoDB.
//
// An operand that cannot be evaluated (a path missing from the item, an
// undefined value placeholder, a non-number in arithmetic) is a
// ValidationException.
func applySetActions(item, source Item, actions []*updateAction, exprValues map[string]AttributeValue) error {
	for _, action := range actions {
		val, err := evalSetValue(source, &action.set, exprValues)
		if err != nil {
			return err
		}

		if err := setPath(item, action.path, &val); err != nil {
			return err
		}
	}

	return nil
}

// evalSetValue evaluates the right-hand side of a SET action.
func evalSetValue(item Item, sv *setValue, exprValues map[string]AttributeValue) (AttributeValue, error) {
	left, err := evalOperand(item, sv.left, exprValues)
	if err != nil || sv.op == "" {
		return left, err
	}

	right, err := evalOperand(item, sv.right, exprValues)
	if err != nil {
		return AttributeValue{}, err
	}

	if left.N == nil || right.N == nil {
		return AttributeValue{}, newValidationException(msgIncorrectOperandType)
	}

	leftNum, okLeft := parseNumber(*left.N)
	rightNum, okRight := parseNumber(*right.N)

	if !okLeft || !okRight {
		return AttributeValue{}, newValidationException(msgIncorrectOperandType)
	}

	result := new(big.Rat)
	if sv.op == tokenPlus {
		result.Add(leftNum, rightNum)
	} else {
		result.Sub(leftNum, rightNum)
	}

	resultStr, err := storedNumber(result)
	if err != nil {
		return AttributeValue{}, err
	}

	return AttributeValue{N: &resultStr}, nil
}

// evalOperand evaluates one operand against item. A path that does not exist
// in the item and a value placeholder that was not supplied are
// ValidationExceptions.
func evalOperand(item Item, op updateOperand, exprValues map[string]AttributeValue) (AttributeValue, error) {
	switch op.kind {
	case operandValue:
		return lookupValuePlaceholder(op.name, exprValues)
	case operandPath:
		val, found := getPath(item, op.path)
		if !found {
			return AttributeValue{}, newValidationException(msgMissingAttribute)
		}

		return val, nil
	case operandFunc:
		if op.name == funcIfNotExists {
			if val, found := getPath(item, op.args[0].path); found {
				return val, nil
			}

			return evalOperand(item, op.args[1], exprValues)
		}

		return evalListAppend(item, op, exprValues)
	default:
		return AttributeValue{}, newValidationException(updateExpressionPrefix + "Syntax error")
	}
}

// evalListAppend evaluates list_append(a, b). Like DynamoDB it rejects, with a
// ValidationException, an operand that does not exist in the item and an
// operand that is not a list.
func evalListAppend(item Item, fn updateOperand, exprValues map[string]AttributeValue) (AttributeValue, error) {
	list := []*AttributeValue{}

	for _, arg := range fn.args {
		val, err := evalOperand(item, arg, exprValues)
		if err != nil {
			return AttributeValue{}, err
		}

		if val.L == nil {
			return AttributeValue{}, newValidationException(msgListAppendOperandType + attributeTypeDescriptor(&val))
		}

		list = append(list, val.L...)
	}

	return AttributeValue{L: list}, nil
}

// applyAddActions applies ADD path :val. A number is added to the existing
// number and the elements of a set are merged into the existing set.
func applyAddActions(item Item, actions []*updateAction, exprValues map[string]AttributeValue) error {
	for _, action := range actions {
		val, err := lookupValuePlaceholder(action.placeholder, exprValues)
		if err != nil {
			return err
		}

		existing, exists := getPath(item, action.path)

		// ADD never changes the type of an attribute.
		if exists && (val.N != nil || isSet(&val)) &&
			attributeTypeDescriptor(&existing) != attributeTypeDescriptor(&val) {
			return newValidationException(msgIncorrectOperandType)
		}

		merged, err := addAttributeValue(&existing, exists, &val)
		if err != nil {
			return err
		}

		if err := setPath(item, action.path, &merged); err != nil {
			return err
		}
	}

	return nil
}

// applyDeleteActions applies DELETE path :val, which removes elements from a
// set. A set left empty is removed from the item.
func applyDeleteActions(item Item, actions []*updateAction, exprValues map[string]AttributeValue) error {
	for _, action := range actions {
		val, err := lookupValuePlaceholder(action.placeholder, exprValues)
		if err != nil {
			return err
		}

		existing, exists := getPath(item, action.path)
		if !exists {
			continue
		}

		if !isSet(&val) {
			continue
		}

		if attributeTypeDescriptor(&existing) != attributeTypeDescriptor(&val) {
			return newValidationException(msgIncorrectOperandType)
		}

		remaining := AttributeValue{
			SS: subtractStringSet(existing.SS, val.SS),
			NS: subtractStringSet(existing.NS, val.NS),
			BS: subtractBinarySet(existing.BS, val.BS),
		}

		if len(remaining.SS)+len(remaining.NS)+len(remaining.BS) == 0 {
			removePath(item, action.path)

			continue
		}

		if err := setPath(item, action.path, &remaining); err != nil {
			return err
		}
	}

	return nil
}

// applyRemoveActions applies REMOVE path, ignoring paths that do not exist.
func applyRemoveActions(item Item, actions []*updateAction) {
	for _, action := range actions {
		removePath(item, action.path)
	}
}
