package dynamodb

import (
	"testing"
)

// In a transaction, an operand type that the request alone decides refuses the
// request; one that depends on the item gives way to a false condition.
func TestTransactWriteItems_UpdateOperandTypes(t *testing.T) {
	t.Parallel()

	svc := newHandlerService(t)
	mustCall(t, svc, "CreateTable", `{"TableName":"t",
		"KeySchema":[{"AttributeName":"pk","KeyType":"HASH"}],
		"AttributeDefinitions":[{"AttributeName":"pk","AttributeType":"S"}]}`)
	mustCall(t, svc, "PutItem", `{"TableName":"t","Item":{"pk":{"S":"p"},"s":{"S":"text"},"l":{"L":[]}}}`)

	const listType = "Invalid UpdateExpression: Incorrect operand type for operator or function; " +
		"operator or function: list_append, operand type: S"

	const cancelled = "Transaction cancelled, please refer cancellation reasons " +
		"for specific reasons [CancellationReason]"

	values := `{":s":{"S":"x"},":n":{"N":"1"},":l":{"L":[]}}`

	for _, tt := range []struct {
		name, update, want string
	}{
		{"string plus number", "SET a = :s + :n", msgIncorrectOperandType},
		{"number minus string", "SET a = :n - :s", msgIncorrectOperandType},
		{"attribute plus string", "SET a = missing + :s", msgIncorrectOperandType},
		{"second action", "SET a = :n, b = :n + :s", msgIncorrectOperandType},
		{"list_append of a string value", "SET a = list_append(:s, :l)", listType},
		{"list_append of a string value second", "SET a = list_append(missing, :s)", listType},
		{"attribute that is not a number", "SET a = s + :n", cancelled},
		{"attribute that is not a list", "SET a = list_append(s, :l)", cancelled},
		{"if_not_exists of an attribute", "SET a = if_not_exists(s, :n) + :n", cancelled},
	} {
		update := `{"TransactItems":[{"Update":{"TableName":"t","Key":{"pk":{"S":"p"}},
			"ConditionExpression":"attribute_not_exists(pk)","UpdateExpression":"` + tt.update + `",
			"ExpressionAttributeValues":` + values + `}}]}`

		if got := call(t, svc, "TransactWriteItems", update); got.message() != tt.want {
			t.Errorf("%s: %q = %v, want %q", tt.name, tt.update, got.body, tt.want)
		}
	}
}
