package dynamodb

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

const createKeyedTable = `{"TableName":"t",
	"KeySchema":[{"AttributeName":"pk","KeyType":"HASH"}],
	"AttributeDefinitions":[{"AttributeName":"pk","AttributeType":"S"}]}`

// The values most of the update expressions below share.
const (
	numberOneValue = `":v":{"N":"1"}`
	stringValueV   = `":v":{"S":"v"}`
)

// updateOnce stores an item with the given attributes, applies the update
// expression to it and returns the answer and the item as it then stands.
func updateOnce(t *testing.T, attributes, expression, values string) (answer, any) {
	t.Helper()

	svc := newHandlerService(t)
	mustCall(t, svc, "CreateTable", createKeyedTable)

	item := `{"pk":{"S":"p"}}`
	if attributes != "" {
		item = `{"pk":{"S":"p"},` + attributes + `}`
	}

	mustCall(t, svc, putItemAction, `{"TableName":"t","Item":`+item+`}`)

	body := `{"TableName":"t","Key":{"pk":{"S":"p"}},"UpdateExpression":"` + expression + `"`
	if values != "" {
		body += `,"ExpressionAttributeValues":{` + values + `}`
	}

	got := call(t, svc, updateItemAction, body+`}`)
	stored := mustCall(t, svc, getItemAction, `{"TableName":"t","Key":{"pk":{"S":"p"}}}`)

	return got, stored.body["Item"]
}

func TestUpdateItem_UpdateExpression(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name, item, expression, values, want string
	}{
		{"arithmetic keeps all 38 digits", `"n":{"N":"0.9999999999999999999999999999999999997"}`,
			"SET n = n + :v", numberOneValue, `"n":{"N":"1.9999999999999999999999999999999999997"}`},
		{"minus", `"n":{"N":"10"}`, "SET n = n - :v", `":v":{"N":"3"}`, `"n":{"N":"7"}`},
		{"every SET reads the item as it was", `"a":{"S":"1"},"b":{"S":"2"}`,
			"SET a = b, b = a", "", `"a":{"S":"2"},"b":{"S":"1"}`},
		{"if_not_exists keeps what is there", `"a":{"S":"old"}`,
			"SET a = if_not_exists(a, :v), b = if_not_exists(b, :v)", `":v":{"S":"new"}`,
			`"a":{"S":"old"},"b":{"S":"new"}`},
		{"list_append joins in argument order", `"l":{"L":[{"S":"a"}]}`,
			"SET l = list_append(:v, l), m = list_append(l, :v)", `":v":{"L":[{"S":"b"}]}`,
			`"l":{"L":[{"S":"b"},{"S":"a"}]},"m":{"L":[{"S":"a"},{"S":"b"}]}`},
		{"nested path and past the end of a list", `"m":{"M":{}},"l":{"L":[{"S":"a"}]}`,
			"SET m.k = :v, l[5] = :v", stringValueV,
			`"m":{"M":{"k":{"S":"v"}}},"l":{"L":[{"S":"a"},{"S":"v"}]}`},
		{"remove a list element", `"l":{"L":[{"S":"a"},{"S":"b"},{"S":"c"}]}`,
			"REMOVE l[1]", "", `"l":{"L":[{"S":"a"},{"S":"c"}]}`},
		{"ADD sums numbers and unites sets", `"n":{"N":"1"},"s":{"SS":["a","c"]}`,
			"ADD n :n, s :s, fresh :n", `":n":{"N":"2"},":s":{"SS":["a","b"]}`,
			`"n":{"N":"3"},"s":{"SS":["a","b","c"]},"fresh":{"N":"2"}`},
		{"DELETE drops a set it empties", `"s":{"SS":["a","b"]},"t":{"SS":["a"]}`,
			"DELETE s :v, t :v", `":v":{"SS":["a"]}`, `"s":{"SS":["b"]}`},
		{"keywords in any case, one clause a line", `"b":{"S":"x"},"n":{"N":"1"}`,
			`set a = :v\nRemove b\nadd n :n`, stringValueV + `,":n":{"N":"1"}`, `"a":{"S":"v"},"n":{"N":"2"}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, stored := updateOnce(t, tt.item, tt.expression, tt.values)

			var want map[string]any
			if err := json.Unmarshal([]byte(`{"pk":{"S":"p"},`+tt.want+`}`), &want); err != nil {
				t.Fatal(err)
			}

			if got.status != 200 || !reflect.DeepEqual(stored, any(want)) {
				t.Errorf("answer = %d %v, item = %v, want %v", got.status, got.body, stored, want)
			}
		})
	}
}

// A refused update leaves the item as it was.
func TestUpdateItem_UpdateExpressionRefused(t *testing.T) {
	t.Parallel()

	const item = `"n":{"N":"1"},"s":{"S":"x"},"l":{"L":[]}`

	tests := []struct {
		expression, values, want string
	}{
		{" ", "", "The expression can not be empty"},
		{"SET a = :v SET b = :v", stringValueV, `"SET" section can only be used once`},
		{"SET a = :v junk", stringValueV, "Syntax error"},
		{"SET pk = :v", `":v":{"S":"q"}`, "Cannot update key attribute pk"},
		{"REMOVE pk", "", "Cannot update key attribute pk"},
		{"SET a = missing + :v", numberOneValue, "does not exist in the item"},
		{"SET zz.a = :v", numberOneValue, "document path provided in the update expression is invalid"},
		{"SET n = n + :v, s = s + :v", numberOneValue, "incorrect data type"},
		{"ADD s :v", numberOneValue, "incorrect data type"},
		{"ADD n :v", `":v":{"S":"a"}`, "operand type"},
		{"SET l = list_append(l, :v)", `":v":{"S":"a"}`, "operand type"},
	}

	for _, tt := range tests {
		t.Run(tt.expression, func(t *testing.T) {
			t.Parallel()

			got, stored := updateOnce(t, item, tt.expression, tt.values)

			var want map[string]any
			if err := json.Unmarshal([]byte(`{"pk":{"S":"p"},`+item+`}`), &want); err != nil {
				t.Fatal(err)
			}

			if got.status != 400 || !strings.Contains(got.message(), tt.want) {
				t.Errorf("answer = %d %v, want a refusal holding %q", got.status, got.body, tt.want)
			}

			// An empty list is stored as one.
			if !reflect.DeepEqual(stored, any(want)) {
				t.Errorf("item = %v, want %v", stored, want)
			}
		})
	}
}

// A transaction refuses a change of a key attribute as a single write does.
func TestTransactWriteItems_UpdateOfAKeyAttribute(t *testing.T) {
	t.Parallel()

	svc := newHandlerService(t)
	mustCall(t, svc, "CreateTable", createKeyedTable)

	got := call(t, svc, transactWriteAction, `{"TransactItems":[{"Update":{"TableName":"t","Key":{"pk":{"S":"p"}},
		"UpdateExpression":"REMOVE pk"}}]}`)
	if !strings.Contains(got.message(), "Cannot update key attribute pk") {
		t.Errorf("answer = %d %v, want the refusal of the key attribute", got.status, got.body)
	}
}
