package dynamodb

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

const (
	cancelledFor    = "Transaction cancelled, please refer cancellation reasons for specific reasons "
	schemaMismatch  = "The provided key element does not match the schema"
	noReason        = `{"Code":"None"}`
	schemaMismatchR = `{"Code":"ValidationError","Message":"` + schemaMismatch + `"}`
)

// assertReasons fails the test unless got is a cancelled transaction with the
// given codes in its message and the given reasons, written as JSON.
func assertReasons(t *testing.T, got answer, codes, reasons string) {
	t.Helper()

	kind, _ := got.body["__type"].(string)
	if got.status != http.StatusBadRequest || kind != errCodeTransactionCanceled || got.message() != cancelledFor+codes {
		t.Errorf("answer = %d %v, want %s %s", got.status, got.body, errCodeTransactionCanceled, codes)

		return
	}

	encoded, err := json.Marshal(got.body["CancellationReasons"])
	if err != nil {
		t.Fatal(err)
	}

	if string(encoded) != reasons {
		t.Errorf("CancellationReasons = %s, want %s", encoded, reasons)
	}
}

func newKeyedService(t *testing.T) *Service {
	t.Helper()

	svc := newHandlerService(t)
	mustCall(t, svc, "CreateTable", createKeyedTable)
	mustCall(t, svc, "PutItem", `{"TableName":"t","Item":{"pk":{"S":"p"}}}`)

	return svc
}

// The message of a cancelled transaction lists the code of every action, and a
// failed condition carries the item when the action asks for it.
func TestTransactWriteItems_CancellationMessage(t *testing.T) {
	t.Parallel()

	svc := newKeyedService(t)
	got := call(t, svc, "TransactWriteItems", `{"TransactItems":[
		{"ConditionCheck":{"TableName":"t","Key":{"pk":{"S":"p"}},"ConditionExpression":"attribute_not_exists(pk)",
			"ReturnValuesOnConditionCheckFailure":"ALL_OLD"}},
		{"Put":{"TableName":"t","Item":{"pk":{"S":"q"}}}}]}`)

	assertReasons(t, got, "[ConditionalCheckFailed, None]", `[{"Code":"ConditionalCheckFailed",`+
		`"Item":{"pk":{"S":"p"}},"Message":"The conditional request failed"},`+noReason+`]`)
}

// A table key of another type cancels the transaction. A Put names the key; the
// actions that take a Key answer as for any key that does not fit the schema.
func TestTransactWriteItems_TableKeyOfAnotherType(t *testing.T) {
	t.Parallel()

	svc := newKeyedService(t)

	for _, tt := range []struct{ typ, value string }{
		{"N", numberValue},
		{"L", listValue},
	} {
		put := call(t, svc, "TransactWriteItems", `{"TransactItems":[
			{"Put":{"TableName":"t","Item":{"pk":`+tt.value+`}}}]}`)
		assertReasons(t, put, "[ValidationError]", `[{"Code":"ValidationError","Message":`+
			`"One or more parameter values were invalid: Type mismatch for key pk expected: S actual: `+tt.typ+`"}]`)

		key := `"TableName":"t","Key":{"pk":` + tt.value + `}`
		for _, action := range []string{
			`{"Update":{` + key + `,"UpdateExpression":"REMOVE a"}}`,
			`{"Delete":{` + key + `}}`,
			`{"ConditionCheck":{` + key + `,"ConditionExpression":"attribute_not_exists(pk)"}}`,
		} {
			got := call(t, svc, "TransactWriteItems", `{"TransactItems":[`+action+`]}`)
			assertReasons(t, got, "[ValidationError]", `[`+schemaMismatchR+`]`)
		}
	}

	const empty = "One or more parameter values are not valid. " +
		"The AttributeValue for a key attribute cannot contain an empty string value. Key: pk"

	for _, action := range []string{
		`{"Put":{"TableName":"t","Item":{"pk":{"S":""}}}}`,
		`{"Delete":{"TableName":"t","Key":{"pk":{"S":""}}}}`,
	} {
		assertRefusal(t, call(t, svc, "TransactWriteItems", `{"TransactItems":[`+action+`]}`), empty)
	}
}

// A fault of an expression that the request alone shows refuses the request
// before the keys are looked at, so a key of another type cancels nothing then.
func TestTransactWriteItems_ExpressionBeforeKeyType(t *testing.T) {
	t.Parallel()

	svc := newKeyedService(t)
	wrongKey := `"TableName":"t","Key":{"pk":{"N":"5"}}`
	wrongItem := `"TableName":"t","Item":{"pk":{"N":"5"}}`
	actions := map[string]string{
		"Put": wrongItem, "Delete": wrongKey, "ConditionCheck": wrongKey, "Update": wrongKey,
	}
	write := func(action, members string) answer {
		return call(t, svc, "TransactWriteItems", `{"TransactItems":[{"`+action+`":{`+actions[action]+`,`+members+`}}]}`)
	}

	const (
		values    = `,"ExpressionAttributeValues":{":s":{"S":"x"},":n":{"N":"1"}}`
		undefined = "attribute value: :nope"
	)

	for action := range actions {
		for _, tt := range []struct{ condition, want string }{
			{"a = =", "Invalid ConditionExpression: Syntax error"},
			{"a = :nope", undefined},
			{"#nope = :s", "attribute name: #nope"},
		} {
			members := `"ConditionExpression":"` + tt.condition + `"` + values
			if action == "Update" {
				members += `,"UpdateExpression":"REMOVE a"`
			}

			assertRefusalOf(t, write(action, members), action+" "+tt.condition, tt.want)
		}
	}

	for _, tt := range []struct{ update, want string }{
		{"SET = =", "Invalid UpdateExpression: Syntax error"},
		{"SET #nope = :s", "attribute name: #nope"},
		{"SET a = :nope", undefined},
		{"SET a = missing + :nope", undefined},
		{"SET a = list_append(a, if_not_exists(b, :nope))", undefined},
		{"ADD a :nope", undefined},
		{"DELETE a :n", incorrectOperandType},
		{"SET a = a + :s", "incorrect data type"},
		{"SET pk = :s, a = :n", "Cannot update key attribute pk"},
	} {
		assertRefusalOf(t, write("Update", `"UpdateExpression":"`+tt.update+`"`+values), tt.update, tt.want)
	}

	// An expression that is sound, or whose fault depends on the item, leaves
	// the key to cancel the transaction.
	for _, members := range []string{
		`"UpdateExpression":"SET a = if_not_exists(a, :s), b = list_append(b, b)",` +
			`"ConditionExpression":"attribute_not_exists(a)"` + `,"ExpressionAttributeValues":{":s":{"S":"x"}}`,
		`"UpdateExpression":"SET a = a + :n","ExpressionAttributeValues":{":n":{"N":"1"}}`,
	} {
		assertReasons(t, write("Update", members), "[ValidationError]", `[`+schemaMismatchR+`]`)
	}
}

// An index key of another type cancels a Put only when its expression is sound.
func TestTransactWriteItems_ExpressionBeforeIndexKeyType(t *testing.T) {
	t.Parallel()

	svc := newHandlerService(t)
	mustCall(t, svc, "CreateTable", createTwiceIndexedTable)

	got := call(t, svc, "TransactWriteItems", `{"TransactItems":[{"Put":{"TableName":"t",
		"Item":{"pk":{"S":"p"},"gk":{"N":"5"}},"ConditionExpression":"a = ="}}]}`)
	assertRefusalOf(t, got, "Put", "Invalid ConditionExpression: Syntax error")
}

// A faulty expression refuses the request before any table is looked up,
// whichever action carries it. Of two faulty ones, the first is reported.
func TestTransactWriteItems_ExpressionBeforeMissingTable(t *testing.T) {
	t.Parallel()

	svc := newKeyedService(t)
	write := func(actions ...string) answer {
		return call(t, svc, "TransactWriteItems", `{"TransactItems":[`+strings.Join(actions, ",")+`]}`)
	}

	const (
		missing = `{"Put":{"TableName":"absent","Item":{"pk":{"S":"a"}}}}`
		check   = `{"ConditionCheck":{"TableName":"t","Key":{"pk":{"S":"p"}},"ConditionExpression":"attribute_not_exists("}}`
		update  = `{"Update":{"TableName":"t","Key":{"pk":{"S":"q"}},"UpdateExpression":"SET = ="}}`
		// The text DynamoDB was measured to answer for check.
		syntax = `Invalid ConditionExpression: Syntax error; token: "<EOF>", near: "("`
	)

	assertRefusal(t, write(missing, check), syntax)
	assertRefusalOf(t, write(missing, update), "an update after a missing table", "Invalid UpdateExpression: Syntax error")
	assertRefusal(t, write(check, update), syntax)
	assertRefusalOf(t, write(update, check), "an update before a condition", "Invalid UpdateExpression: Syntax error")

	got := write(missing, `{"ConditionCheck":{"TableName":"t","Key":{"pk":{"S":"p"}},"ConditionExpression":"attribute_exists(pk)"}}`)
	if kind, _ := got.body["__type"].(string); !strings.HasSuffix(kind, errCodeResourceNotFound) {
		t.Errorf("sound expressions after a missing table: answer = %d %v, want %s", got.status, got.body, errCodeResourceNotFound)
	}
}

// assertRefusalOf fails the test unless got is a ValidationException whose
// message holds want.
func assertRefusalOf(t *testing.T, got answer, name, want string) {
	t.Helper()

	kind, _ := got.body["__type"].(string)
	if got.status != http.StatusBadRequest || !strings.HasSuffix(kind, errCodeValidation) ||
		!strings.Contains(got.message(), want) {
		t.Errorf("%s: answer = %d %v, want %s with %q", name, got.status, got.body, errCodeValidation, want)
	}
}

// PutItem names the table key of another type, where a batch answers as for any
// key that does not fit the schema.
func TestPutItem_TableKeyOfAnotherType(t *testing.T) {
	t.Parallel()

	svc := newKeyedService(t)

	for _, tt := range []struct{ typ, value string }{
		{"N", numberValue},
		{"L", listValue},
		{"NULL", `{"NULL":true}`},
	} {
		item := `{"pk":` + tt.value + `}`

		assertRefusal(t, call(t, svc, "PutItem", `{"TableName":"t","Item":`+item+`}`),
			"One or more parameter values were invalid: Type mismatch for key pk expected: S actual: "+tt.typ)
		assertRefusal(t, call(t, svc, "BatchWriteItem",
			`{"RequestItems":{"t":[{"PutRequest":{"Item":`+item+`}}]}}`), schemaMismatch)
	}
}

// A value that an expression uses and the request does not define is refused
// with the name of the expression. A write of one item puts DynamoDB's envelope
// around it; a transaction does not.
func TestWrite_UndefinedValueNamesTheExpression(t *testing.T) {
	t.Parallel()

	const (
		undefined = "An expression attribute value used in expression is not defined; attribute value: :v"
		inUpdate  = "Invalid UpdateExpression: " + undefined
		inCheck   = "Invalid ConditionExpression: " + undefined
		envelope  = "1 validation error detected: "

		key     = `"TableName":"t","Key":{"pk":{"S":"p"}}`
		update  = key + `,"UpdateExpression":"SET a = :v"`
		checked = `,"ConditionExpression":"a = :v"`
	)

	svc := newKeyedService(t)

	assertRefusal(t, call(t, svc, updateItemAction, `{`+update+`}`), envelope+inUpdate)
	assertRefusal(t, call(t, svc, updateItemAction, `{`+key+checked+`}`), envelope+inCheck)
	assertRefusal(t, call(t, svc, deleteItemAction, `{`+key+checked+`}`), envelope+inCheck)
	assertRefusal(t, call(t, svc, putItemAction, `{"TableName":"t","Item":{"pk":{"S":"p"}}`+checked+`}`), envelope+inCheck)
	assertRefusal(t, call(t, svc, transactWriteAction, `{"TransactItems":[{"Update":{`+update+`}}]}`), inUpdate)
	assertRefusal(t, call(t, svc, transactWriteAction, `{"TransactItems":[{"Delete":{`+key+checked+`}}]}`), inCheck)
}

const incorrectOperandType = "Incorrect operand type"

// The other refusals of an expression that DynamoDB was measured to envelope on
// a write of one item, and not in a transaction.
func TestWrite_ExpressionRefusalEnvelope(t *testing.T) {
	t.Parallel()

	svc := newKeyedService(t)

	const (
		envelope = "1 validation error detected: "
		key      = `"TableName":"t","Key":{"pk":{"S":"p"}}`
		ofS      = `{":v":{"S":"x"}}`
		ofN      = `{":v":{"N":"1"}}`
		update   = "UpdateExpression"
		check    = paramConditionExpression
	)

	for _, tt := range []struct{ member, expression, values, refusal string }{
		{update, "SET a = ", "", "Syntax error"},
		{update, "SET a = #u", "", "An expression attribute name"},
		{update, "SET a = foo(b)", "", "Invalid function name"},
		{update, "SET a = if_not_exists(b)", "", "Incorrect number of operands"},
		{update, "DELETE a :v", ofS, incorrectOperandType},
		{update, " ", "", ""},
		{check, "a = =", "", "Syntax error"},
		{check, "attribute_exists(#u)", "", "An expression attribute name"},
		{check, "foo(a)", "", "Invalid function name"},
		{check, "a = attribute_exists(b)", "", "The function is not allowed"},
		{check, "attribute_exists(a, b)", "", "Incorrect number of operands"},
		{check, "begins_with(a, :v)", ofN, incorrectOperandType},
		{check, "((a)) = :v", ofS, "The expression has redundant parentheses"},
	} {
		body := key + `,"` + tt.member + `":"` + tt.expression + `"`
		if tt.values != "" {
			body += `,"ExpressionAttributeValues":` + tt.values
		}

		want := envelope + "Invalid " + tt.member + ": " + tt.refusal

		actions := map[string]string{updateItemAction: `{` + body + `}`}
		if tt.member == check {
			actions[deleteItemAction] = `{` + body + `}`
			actions[putItemAction] = `{` + strings.Replace(body, `"Key"`, `"Item"`, 1) + `}`
		}

		for action, sent := range actions {
			if got := call(t, svc, action, sent); !strings.HasPrefix(got.message(), want) {
				t.Errorf("%s %q = %v, want a message from %q", action, tt.expression, got.body, want)
			}
		}
	}

	got := call(t, svc, transactWriteAction, `{"TransactItems":[{"Delete":{`+key+`,"ConditionExpression":"a = ="}}]}`)
	assertRefusalOf(t, got, "TransactWriteItems", "Invalid ConditionExpression: Syntax error")

	if strings.HasPrefix(got.message(), envelope) {
		t.Errorf("TransactWriteItems = %q, want no envelope", got.message())
	}
}

// TransactGetItems reports a Key that does not fit the schema as a cancellation.
func TestTransactGetItems_KeyNotMatchingSchema(t *testing.T) {
	t.Parallel()

	svc := newKeyedService(t)
	get := func(key string) string { return `{"Get":{"TableName":"t","Key":` + key + `}}` }

	// DynamoDB was measured with a missing key; the other two are alike by
	// analogy.
	for _, key := range []string{`{}`, `{"pk":{"N":"5"}}`, `{"pk":{"S":"p"},"other":{"S":"x"}}`} {
		got := call(t, svc, "TransactGetItems", `{"TransactItems":[`+get(`{"pk":{"S":"p"}}`)+`,`+get(key)+`]}`)
		assertReasons(t, got, "[None, ValidationError]", `[`+noReason+`,`+schemaMismatchR+`]`)
	}
}
