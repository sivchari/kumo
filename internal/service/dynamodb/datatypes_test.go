package dynamodb

import (
	"testing"
)

const (
	// severalTypes is the text DynamoDB was measured to answer.
	severalTypes = "Supplied AttributeValue has more than one datatypes set, " +
		"must contain exactly one of the supported datatypes"
	severalTypesOfV = "ExpressionAttributeValues contains invalid value: " + severalTypes + " for key :v"

	stringAndNumber = `{"S":"p","N":"1"}`
	twoTypedKey     = `"TableName":"t","Key":{"pk":` + stringAndNumber + `}`
	twoTypedValues  = `"ExpressionAttributeValues":{":v":` + stringAndNumber + `}`
	ofPartition     = `"TableName":"t","KeyConditionExpression":"pk = :v",`
)

// An attribute value with two datatypes is refused wherever a request holds
// one, and names its placeholder where it is an expression attribute value.
func TestAttributeValue_SeveralDatatypes(t *testing.T) {
	t.Parallel()

	svc := newKeyedService(t)
	item := func(value string) string { return `{"TableName":"t","Item":{"pk":{"S":"q"},"a":` + value + `}}` }

	for _, tt := range []struct{ action, body, want string }{
		{putItemAction, item(stringAndNumber), severalTypes},
		{putItemAction, item(`{"S":"x","BOOL":true}`), severalTypes},
		{putItemAction, item(`{"S":"x","SS":["a"]}`), severalTypes},
		{putItemAction, item(`{"L":[` + stringAndNumber + `]}`), severalTypes},
		{putItemAction, item(`{"M":{"k":` + stringAndNumber + `}}`), severalTypes},
		{"GetItem", `{` + twoTypedKey + `}`, severalTypes},
		{deleteItemAction, `{` + twoTypedKey + `}`, severalTypes},
		{updateItemAction, `{` + twoTypedKey + `}`, severalTypes},
		{"BatchGetItem", `{"RequestItems":{"t":{"Keys":[{"pk":` + stringAndNumber + `}]}}}`, severalTypes},
		{batchWriteAction, `{"RequestItems":{"t":[{"PutRequest":{"Item":{"pk":` + stringAndNumber + `}}}]}}`, severalTypes},
		{batchWriteAction, `{"RequestItems":{"t":[{"DeleteRequest":{"Key":{"pk":` + stringAndNumber + `}}}]}}`, severalTypes},
		{"TransactGetItems", `{"TransactItems":[{"Get":{` + twoTypedKey + `}}]}`, severalTypes},
		{transactWriteAction, `{"TransactItems":[{"Put":{"TableName":"t","Item":{"pk":` + stringAndNumber + `}}}]}`,
			severalTypes},
		{scanAction, `{"TableName":"t","ExclusiveStartKey":{"pk":` + stringAndNumber + `}}`, severalTypes},
		{scanAction, `{"TableName":"t","ScanFilter":{"a":{"ComparisonOperator":"EQ",
			"AttributeValueList":[` + stringAndNumber + `]}}}`, severalTypes},
		{updateItemAction, `{"TableName":"t","Key":{"pk":{"S":"p"}},
			"AttributeUpdates":{"a":{"Action":"PUT","Value":` + stringAndNumber + `}}}`, severalTypes},
		{queryAction, `{` + ofPartition + twoTypedValues + `}`, severalTypesOfV},
		{updateItemAction, `{"TableName":"t","Key":{"pk":{"S":"p"}},"UpdateExpression":"SET a = :v",` +
			twoTypedValues + `}`, severalTypesOfV},
		{transactWriteAction, `{"TransactItems":[{"Delete":{"TableName":"t","Key":{"pk":{"S":"p"}},
			"ConditionExpression":"pk = :v",` + twoTypedValues + `}}]}`, severalTypesOfV},
	} {
		got := call(t, svc, tt.action, tt.body)
		if got.message() != tt.want {
			t.Errorf("%s %s: answer = %d %v, want %q", tt.action, tt.body, got.status, got.body, tt.want)
		}
	}
}

// What DynamoDB reads as one datatype, or does not read, is served.
func TestAttributeValue_SeveralDatatypesNotRead(t *testing.T) {
	t.Parallel()

	svc := newKeyedService(t)

	// A null payload and an unknown descriptor count as absent, and attributes
	// may be named as the datatypes are.
	for _, item := range []string{
		`{"pk":{"S":"a"},"a":{"S":"x","N":null}}`,
		`{"pk":{"S":"b"},"a":{"S":"x","X":"1"}}`,
		`{"pk":{"S":"c"},"S":{"S":"x"},"N":{"N":"1"},"M":{"M":{}}}`,
	} {
		mustCall(t, svc, putItemAction, `{"TableName":"t","Item":`+item+`}`)
	}

	// A transaction Put or Delete without a condition does not read its values.
	mustCall(t, svc, transactWriteAction, `{"TransactItems":[
		{"Put":{"TableName":"t","Item":{"pk":{"S":"d"}},`+twoTypedValues+`}},
		{"Delete":{"TableName":"t","Key":{"pk":{"S":"p"}},`+twoTypedValues+`}}]}`)

	// An AttributeValueList without an operator is refused for that first.
	got := call(t, svc, putItemAction, `{"TableName":"t","Item":{"pk":{"S":"e"}},
		"Expected":{"a":{"AttributeValueList":[`+stringAndNumber+`]}}}`)
	if got.message() == severalTypes || got.status == 200 {
		t.Errorf("Expected without an operator: answer = %d %v, want the refusal of the operator", got.status, got.body)
	}
}
