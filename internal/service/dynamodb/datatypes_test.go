package dynamodb

import (
	"reflect"
	"testing"
)

const (
	// The texts DynamoDB was measured to answer.
	severalTypes = "Supplied AttributeValue has more than one datatypes set, " +
		"must contain exactly one of the supported datatypes"
	noType    = "Supplied AttributeValue is empty, must contain exactly one of the supported datatypes"
	nullValue = "The supplied Item contains a null AttributeValue"
	ofV       = "ExpressionAttributeValues contains invalid value: "
)

// An attribute value must state exactly one datatype, wherever a request holds
// one.
func TestAttributeValue_Datatype(t *testing.T) {
	t.Parallel()

	svc := newKeyedService(t)

	const (
		two = `{"S":"p","N":"1"}`
		put = `{"TableName":"t","Item":{"pk":{"S":"q"},"a":`
	)

	for _, tt := range []struct{ action, body, want string }{
		{putItemAction, put + two + `}}`, severalTypes},
		{putItemAction, put + `{"M":{"k":{"L":[` + two + `]}}}}}`, severalTypes},
		{putItemAction, put + `{}}}`, noType},
		{putItemAction, put + `{"S":null}}}`, noType},
		{putItemAction, put + `{"s":"a"}}}`, noType},
		{putItemAction, put + `null}}`, nullValue + ": a is null"},
		{putItemAction, put + `{"L":[null]}}}`, nullValue},
		{getItemAction, `{"TableName":"t","Key":{"pk":` + two + `}}`, severalTypes},
		{scanAction, `{"TableName":"t","ExclusiveStartKey":{"pk":{}}}`, "The provided starting key is invalid: " + noType},
		{scanAction, `{"TableName":"t","ScanFilter":{"a":{"ComparisonOperator":"EQ","AttributeValueList":[{}]}}}`, noType},
		{queryAction, `{"TableName":"t","KeyConditionExpression":"pk = :v","ExpressionAttributeValues":{":v":{}}}`,
			ofV + noType + " for key :v"},
		{transactWriteAction, `{"TransactItems":[{"Put":{"TableName":"t","Item":{"pk":` + two + `}}}]}`, severalTypes},
	} {
		got := call(t, svc, tt.action, tt.body)
		if got.message() != tt.want {
			t.Errorf("%s %s: answer = %d %v, want %q", tt.action, tt.body, got.status, got.body, tt.want)
		}
	}
}

// What DynamoDB reads as one datatype is served: a descriptor it does not know,
// in any spelling, and a null payload count as absent.
func TestAttributeValue_DatatypeNotRead(t *testing.T) {
	t.Parallel()

	svc := newKeyedService(t)

	mustCall(t, svc, putItemAction, `{"TableName":"t","Item":{"pk":{"S":"a"},"a":{"S":"x","N":null,"s":"y","n":"1"},`+
		`"b":{"\u0053":"escaped"},"S":{"M":{}}}}`)

	got := mustCall(t, svc, getItemAction, `{"TableName":"t","Key":{"pk":{"S":"a"}}}`)
	want := map[string]any{
		"pk": map[string]any{"S": "a"}, "a": map[string]any{"S": "x"}, "b": map[string]any{"S": "escaped"},
		"S": map[string]any{"M": map[string]any{}},
	}

	if !reflect.DeepEqual(got.body["Item"], want) {
		t.Errorf("Item = %v, want %v", got.body["Item"], want)
	}
}
