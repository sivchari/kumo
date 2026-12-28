package dynamodb

import (
	"encoding/json"
	"net/http"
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
		{"N", `{"N":"5"}`},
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
