package dynamodb

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// msgTransactionCanceled is the message of a cancelled transaction, completed
// with the reason code of each action in order.
const msgTransactionCanceled = "Transaction cancelled, please refer cancellation reasons for specific reasons [%s]"

// msgTableKeyType refuses a put, by PutItem or in a transaction, of an item
// with a table key of another type than the table defines.
const msgTableKeyType = "One or more parameter values were invalid: Type mismatch for key %s expected: %s actual: %s"

// cancelTransaction completes reasons the way DynamoDB reports them, where an
// action without an error has the code "None" and no message, and returns the
// error of the cancelled transaction.
func cancelTransaction(reasons []CancellationReason) *TableError {
	codes := make([]string, len(reasons))

	for i := range reasons {
		switch reasons[i].Code {
		case "":
			reasons[i].Code = cancellationReasonNone
		case cancellationReasonConditionalCheckFailed:
			reasons[i].Message = msgConditionalRequestFailed
		}

		codes[i] = reasons[i].Code
	}

	return &TableError{
		Code:    errCodeTransactionCanceled,
		Message: fmt.Sprintf(msgTransactionCanceled, strings.Join(codes, ", ")),
	}
}

// cancelledReadError is the error of a cancelled TransactGetItems, which has no
// other way to return the reasons. It unwraps to the TableError.
type cancelledReadError struct {
	refusal *TableError
	reasons []CancellationReason
}

func (e *cancelledReadError) Error() string { return e.refusal.Error() }

// Unwrap returns the error of the cancelled transaction.
func (e *cancelledReadError) Unwrap() error { return e.refusal }

// keySchemaReason returns the reason that cancels a read of a Key that does not
// fit the schema, or nil and err when err refuses the whole request.
func keySchemaReason(err error) (*CancellationReason, error) {
	var refused *TableError
	if !errors.As(err, &refused) || refused.Message != msgKeySchemaMismatch {
		return nil, err
	}

	return &CancellationReason{Code: cancellationReasonValidationError, Message: refused.Message}, nil
}

// tableKeyTypeMismatch returns the message that names the first table key of
// item whose value is not of the type the table defines for it, or "".
func tableKeyTypeMismatch(table *Table, item Item) string {
	types := keyAttributeTypes(table)

	for _, ks := range table.KeySchema {
		av, ok := item[ks.AttributeName]
		if ok && !matchesKeyAttributeType(av, types[ks.AttributeName]) {
			return fmt.Sprintf(msgTableKeyType, ks.AttributeName, types[ks.AttributeName], attributeTypeDescriptor(&av))
		}
	}

	return ""
}

// hasUntypedKey reports whether a table key of item has a value of no type,
// which a type mismatch could not name.
func hasUntypedKey(table *Table, item Item) bool {
	return slices.ContainsFunc(table.KeySchema, func(ks KeySchemaElement) bool {
		av, ok := item[ks.AttributeName]

		return ok && attributeTypeDescriptor(&av) == ""
	})
}

// wrongTypedKeyReason returns the reason that cancels a write whose Key names
// the table key with a value of another type, or nil.
func wrongTypedKeyReason(table *Table, key Item) *CancellationReason {
	for _, ks := range table.KeySchema {
		if _, ok := key[ks.AttributeName]; !ok {
			return nil
		}
	}

	if len(key) != len(table.KeySchema) || tableKeyTypeMismatch(table, key) == "" {
		return nil
	}

	return &CancellationReason{Code: cancellationReasonValidationError, Message: msgKeySchemaMismatch}
}
