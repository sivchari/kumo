package dynamodb

import (
	"reflect"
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
		{getItemAction, `{` + twoTypedKey + `}`, severalTypes},
		{deleteItemAction, `{` + twoTypedKey + `}`, severalTypes},
		{updateItemAction, `{` + twoTypedKey + `}`, severalTypes},
		{"BatchGetItem", `{"RequestItems":{"t":{"Keys":[{"pk":` + stringAndNumber + `}]}}}`, severalTypes},
		{batchWriteAction, `{"RequestItems":{"t":[{"PutRequest":{"Item":{"pk":` + stringAndNumber + `}}}]}}`, severalTypes},
		{batchWriteAction, `{"RequestItems":{"t":[{"DeleteRequest":{"Key":{"pk":` + stringAndNumber + `}}}]}}`, severalTypes},
		{"TransactGetItems", `{"TransactItems":[{"Get":{` + twoTypedKey + `}}]}`, severalTypes},
		{transactWriteAction, `{"TransactItems":[{"Put":{"TableName":"t","Item":{"pk":` + stringAndNumber + `}}}]}`,
			severalTypes},
		{scanAction, `{"TableName":"t","ExclusiveStartKey":{"pk":` + stringAndNumber + `}}`, atStartKey + severalTypes},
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

const (
	// The texts DynamoDB was measured to answer for a value that states no
	// datatype and for a JSON null in the place of one.
	noType     = "Supplied AttributeValue is empty, must contain exactly one of the supported datatypes"
	nullValue  = "The supplied Item contains a null AttributeValue"
	ofV        = "ExpressionAttributeValues contains invalid value: "
	atStartKey = "The provided starting key is invalid: "
)

// An attribute value without a datatype is refused wherever a request holds
// one, as is a JSON null in its place.
func TestAttributeValue_NoDatatype(t *testing.T) {
	t.Parallel()

	svc := newKeyedService(t)
	item := func(value string) string { return `{"TableName":"t","Item":{"pk":{"S":"q"},"a":` + value + `}}` }
	update := func(value string) string {
		return `{"TableName":"t","Key":{"pk":{"S":"p"}},"UpdateExpression":"SET a = :v",` +
			`"ExpressionAttributeValues":{":v":` + value + `}}`
	}

	for _, tt := range []struct{ action, body, want string }{
		{putItemAction, item(`{}`), noType},
		{putItemAction, item(`{"X":"1"}`), noType},
		{putItemAction, item(`{"S":null}`), noType},
		{putItemAction, item(`{"B":null}`), noType},
		{putItemAction, item(`{"L":[{}]}`), noType},
		{putItemAction, item(`{"M":{"k":{}}}`), noType},
		{putItemAction, item(`null`), nullValue + ": a is null"},
		{putItemAction, item(`{"L":[null]}`), nullValue},
		{putItemAction, item(`{"M":{"k":null}}`), nullValue + ": k is null"},
		{putItemAction, item(`{"L":[null,{"S":"x","N":"1"}]}`), nullValue},
		{putItemAction, `{"TableName":"t","Item":{"pk":{}}}`, noType},
		{transactWriteAction, `{"TransactItems":[{"Put":{"TableName":"t","Item":{"pk":{}}}}]}`, noType},
		{getItemAction, `{"TableName":"t","Key":{"pk":null}}`, nullValue + ": pk is null"},
		{deleteItemAction, `{"TableName":"t","Key":{"pk":{}}}`, noType},
		{queryAction, `{` + ofPartition + `"ExpressionAttributeValues":{":v":{}}}`, ofV + noType + " for key :v"},
		{updateItemAction, update(`null`), ofV + nullValue + " for key :v"},
		{updateItemAction, update(`{"M":{"k":null}}`), ofV + nullValue + ": k is null for key :v"},
		{updateItemAction, `{"TableName":"t","Key":{"pk":{"S":"p"}},
			"AttributeUpdates":{"a":{"Action":"PUT","Value":{}}}}`, noType},
		{scanAction, `{"TableName":"t","ScanFilter":{"a":{"ComparisonOperator":"EQ","AttributeValueList":[{}]}}}`, noType},
		{scanAction, `{"TableName":"t","ExclusiveStartKey":{"pk":{}}}`, atStartKey + noType},
		{scanAction, `{"TableName":"t","ExclusiveStartKey":{"pk":null}}`, atStartKey + nullValue + ": pk is null"},
	} {
		assertRefusal(t, call(t, svc, tt.action, tt.body), tt.want)
	}

	// An action that states no value, and a value that is absent, are served.
	mustCall(t, svc, updateItemAction,
		`{"TableName":"t","Key":{"pk":{"S":"p"}},"AttributeUpdates":{"a":{"Action":"DELETE"}}}`)
	mustCall(t, svc, updateItemAction,
		`{"TableName":"t","Key":{"pk":{"S":"p"}},"AttributeUpdates":{"a":{"Action":"DELETE","Value":null}}}`)

	// Empty values of a type are values.
	mustCall(t, svc, putItemAction, item(`{"M":{"s":{"S":""},"b":{"B":""},"l":{"L":[]},"m":{"M":{}}}}`))
}

// An imported item whose value does not state exactly one datatype is an error.
func TestParseDynamoDBJSONItem_Datatypes(t *testing.T) {
	t.Parallel()

	for _, value := range []string{`{}`, `null`, `{"L":[null]}`, stringAndNumber} {
		if item, err := parseDynamoDBJSONItem([]byte(`{"Item":{"pk":{"S":"a"},"a":` + value + `}}`)); err == nil {
			t.Errorf("parseDynamoDBJSONItem(%s) = %v, want an error", value, item)
		}
	}
}

// A descriptor in another letter case is an unknown one: it states no datatype,
// and beside a known one it is not read.
func TestAttributeValue_DescriptorSpelling(t *testing.T) {
	t.Parallel()

	svc := newKeyedService(t)

	for _, value := range []string{
		`{"s":"a"}`, `{"n":"1"}`, `{"Bool":true}`, `{"ss":["a"]}`, `{"m":{}}`, `{"L":[{"s":"a"}]}`,
		// An escaped name is the name it spells.
		`{"\u0073":"a"}`,
	} {
		assertRefusal(t, call(t, svc, putItemAction, `{"TableName":"t","Item":{"pk":{"S":"q"},"a":`+value+`}}`), noType)
	}

	mustCall(t, svc, putItemAction, `{"TableName":"t","Item":{"pk":{"S":"a"},"a":{"S":"x","s":"y","n":"1"},`+
		`"b":{"\u0053":"escaped"},"c":{"S":"\"}{\"n\":"},"d":{"M":{"s":{"S":"y"}}}}}`)

	got := mustCall(t, svc, getItemAction, `{"TableName":"t","Key":{"pk":{"S":"a"}}}`)
	want := map[string]any{
		"pk": map[string]any{"S": "a"}, "a": map[string]any{"S": "x"}, "b": map[string]any{"S": "escaped"},
		"c": map[string]any{"S": `"}{"n":`}, "d": map[string]any{"M": map[string]any{"s": map[string]any{"S": "y"}}},
	}

	if !reflect.DeepEqual(got.body["Item"], want) {
		t.Errorf("Item = %v, want %v", got.body["Item"], want)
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
