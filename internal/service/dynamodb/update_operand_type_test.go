package dynamodb

import "testing"

// DynamoDB refuses an operand that no item can make fit before it reads the
// item, so neither the condition nor the item changes the answer.
func TestUpdateItem_OperandTypeOfAValue(t *testing.T) {
	t.Parallel()

	svc := newHandlerService(t)
	mustCall(t, svc, "CreateTable", `{"TableName":"t",
		"KeySchema":[{"AttributeName":"pk","KeyType":"HASH"}],
		"AttributeDefinitions":[{"AttributeName":"pk","AttributeType":"S"}]}`)
	mustCall(t, svc, "PutItem", `{"TableName":"t","Item":{"pk":{"S":"p"},"tags":{"SS":["x"]}}}`)

	const (
		prefix = "Invalid UpdateExpression: Incorrect operand type for operator or function; "
		listOf = prefix + "operator or function: list_append, operand type: S"
	)

	wrongType := func(operator, typ string) string {
		return prefix + "operator: " + operator + ", operand type: " + typ +
			", typeSet: ALLOWED_FOR_" + operator + "_OPERAND"
	}

	const (
		deleteTags = "DELETE tags :v"
		text       = `{"S":"x"}`
	)

	for _, tt := range []struct {
		name, update, value, want string
	}{
		{"DELETE a string", deleteTags, text, wrongType("DELETE", "STRING")},
		{"DELETE a number", deleteTags, `{"N":"1"}`, wrongType("DELETE", "NUMBER")},
		{"DELETE a binary", deleteTags, `{"B":"AQ=="}`, wrongType("DELETE", "Binary")},
		{"DELETE a list", deleteTags, `{"L":[]}`, wrongType("DELETE", "LIST")},
		{"DELETE a map", deleteTags, `{"M":{}}`, wrongType("DELETE", "MAP")},
		{"ADD a string", "ADD a :v", text, wrongType("ADD", "STRING")},
		{"ADD a list", "ADD a :v", `{"L":[{"S":"x"}]}`, wrongType("ADD", "LIST")},
		{"nested list_append", "SET a = if_not_exists(a, list_append(:v, :v))", text, listOf},
	} {
		for _, target := range []struct{ name, members string }{
			{"an item", `"Key":{"pk":{"S":"p"}}`},
			{"a missing item", `"Key":{"pk":{"S":"none"}}`},
			{"a false condition", `"Key":{"pk":{"S":"p"}},"ConditionExpression":"attribute_not_exists(pk)"`},
		} {
			request := `"TableName":"t",` + target.members + `,"UpdateExpression":"` + tt.update +
				`","ExpressionAttributeValues":{":v":` + tt.value + `}`

			single := validationErrorPrefix + tt.want
			if got := call(t, svc, "UpdateItem", `{`+request+`}`); got.message() != single {
				t.Errorf("%s on %s: %d %v, want %q", tt.name, target.name, got.status, got.body, single)
			}

			transaction := `{"TransactItems":[{"Update":{` + request + `}}]}`
			if got := call(t, svc, "TransactWriteItems", transaction); got.message() != tt.want {
				t.Errorf("%s in a transaction on %s: %d %v, want %q", tt.name, target.name, got.status, got.body, tt.want)
			}
		}
	}

	stored := mustCall(t, svc, "Scan", `{"TableName":"t"}`)
	if count, _ := stored.body["Count"].(float64); count != 1 {
		t.Errorf("a refused update stored an item: %v", stored.body)
	}
}
