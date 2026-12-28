package dynamodb

import (
	"slices"
	"testing"
)

const (
	// createTwiceIndexedTable keys two indexes on gk, listed against the order
	// of their names.
	createTwiceIndexedTable = `{"TableName":"t",
		"KeySchema":[{"AttributeName":"pk","KeyType":"HASH"}],
		"AttributeDefinitions":[{"AttributeName":"pk","AttributeType":"S"},{"AttributeName":"gk","AttributeType":"S"}],
		"GlobalSecondaryIndexes":[
			{"IndexName":"b","Projection":{"ProjectionType":"ALL"},"KeySchema":[{"AttributeName":"gk","KeyType":"HASH"}]},
			{"IndexName":"a","Projection":{"ProjectionType":"ALL"},"KeySchema":[{"AttributeName":"gk","KeyType":"HASH"}]}]}`

	unsupportedUpdatedKey = "The update expression attempted to update the secondary index key to unsupported type"
	// listValue is a value of a type that no key takes.
	listValue = `{"L":[{"S":"x"}]}`
	// numberValue is a value of another type than a string key.
	numberValue = `{"N":"5"}`
)

// cancellationReason returns the code and message of the only action of a
// cancelled transaction, or two empty strings.
func cancellationReason(got answer) (string, string) {
	reasons, _ := got.body["CancellationReasons"].([]any)
	if len(reasons) != 1 {
		return "", ""
	}

	reason, _ := reasons[0].(map[string]any)
	code, _ := reason["Code"].(string)
	message, _ := reason["Message"].(string)

	return code, message
}

func assertCancellation(t *testing.T, got answer, wantCode, wantMessage string) {
	t.Helper()

	if code, message := cancellationReason(got); code != wantCode || message != wantMessage {
		t.Errorf("answer = %d %v, want reason %s %q", got.status, got.body, wantCode, wantMessage)
	}
}

// An index key takes only the type the table defines it with, and the index
// named is the first of those it keys.
func TestWrite_IndexKeyOfAnotherType(t *testing.T) {
	t.Parallel()

	svc := newHandlerService(t)
	mustCall(t, svc, "CreateTable", createTwiceIndexedTable)
	mustCall(t, svc, "PutItem", `{"TableName":"t","Item":{"pk":{"S":"p"}}}`)

	for _, tt := range []struct{ typ, value string }{
		{"N", numberValue},
		{"L", listValue},
		{"NULL", `{"NULL":true}`},
	} {
		mismatch := "One or more parameter values were invalid: Type mismatch for Index Key gk Expected: S Actual: " +
			tt.typ + " IndexName: a"
		item := `{"pk":{"S":"new"},"gk":` + tt.value + `}`
		update := `"TableName":"t","Key":{"pk":{"S":"p"}},"UpdateExpression":"SET gk = :v",` +
			`"ExpressionAttributeValues":{":v":` + tt.value + `}`

		assertRefusal(t, call(t, svc, "PutItem", `{"TableName":"t","Item":`+item+`}`), mismatch)
		assertRefusal(t, call(t, svc, "BatchWriteItem", `{"RequestItems":{"t":[{"PutRequest":{"Item":`+item+`}}]}}`), mismatch)
		assertRefusal(t, call(t, svc, "UpdateItem", `{`+update+`}`), unsupportedUpdatedKey)

		put := `{"TransactItems":[{"Put":{"TableName":"t","Item":` + item + `}}]}`
		assertCancellation(t, call(t, svc, "TransactWriteItems", put), "ValidationError", mismatch)

		assertCancellation(t, call(t, svc, "TransactWriteItems", `{"TransactItems":[{"Update":{`+update+`}}]}`),
			"ValidationError", mismatch)

		conditional := `{"TransactItems":[{"Update":{` + update + `,"ConditionExpression":"attribute_not_exists(pk)"}}]}`
		assertCancellation(t, call(t, svc, "TransactWriteItems", conditional),
			"ConditionalCheckFailed", msgConditionalRequestFailed)
	}

	got := readPage(t, svc, scanAction, `{"TableName":"t"}`)
	if !slices.Equal(got.items, []string{"p"}) {
		t.Errorf("Scan after the refused writes = %v, want [p]", got.items)
	}
}

// AttributeUpdates is refused as the update expression it stands for is. No
// measurement of the message DynamoDB answers to the legacy form is at hand.
func TestUpdateItem_AttributeUpdatesIndexKeyOfAnotherType(t *testing.T) {
	t.Parallel()

	svc := newHandlerService(t)
	mustCall(t, svc, "CreateTable", createTwiceIndexedTable)
	mustCall(t, svc, "PutItem", `{"TableName":"t","Item":{"pk":{"S":"p"},"gk":{"S":"x"}}}`)

	assertRefusal(t, call(t, svc, "UpdateItem", `{"TableName":"t","Key":{"pk":{"S":"p"}},
		"AttributeUpdates":{"gk":{"Action":"PUT","Value":{"N":"5"}}}}`), unsupportedUpdatedKey)

	got := readPage(t, svc, scanAction, `{"TableName":"t","IndexName":"a"}`)
	if !slices.Equal(got.items, []string{"p"}) {
		t.Errorf("Scan of the index after the refused update = %v, want [p]", got.items)
	}
}

// An item written before its index was created keeps a value of another type.
// It can still be read and deleted, and updated once the update repairs it.
func TestWrite_StoredIndexKeyOfAnotherType(t *testing.T) {
	t.Parallel()

	svc := newHandlerService(t)
	mustCall(t, svc, "CreateTable", createKeyedTable)

	for _, pk := range []string{"repaired", "removed", "replaced", "deleted", "transacted"} {
		mustCall(t, svc, "PutItem", `{"TableName":"t","Item":{"pk":{"S":"`+pk+`"},"gk":{"N":"1"}}}`)
	}

	mustCall(t, svc, "UpdateTable", `{"TableName":"t",
		"AttributeDefinitions":[{"AttributeName":"gk","AttributeType":"S"}],
		"GlobalSecondaryIndexUpdates":[{"Create":{"IndexName":"g",
			"KeySchema":[{"AttributeName":"gk","KeyType":"HASH"}],
			"Projection":{"ProjectionType":"ALL"},
			"ProvisionedThroughput":{"ReadCapacityUnits":1,"WriteCapacityUnits":1}}}]}`)

	key := func(pk string) string { return `"TableName":"t","Key":{"pk":{"S":"` + pk + `"}}` }
	touch := `,"UpdateExpression":"SET touched = :v","ExpressionAttributeValues":{":v":{"BOOL":true}}`

	mustCall(t, svc, "GetItem", `{`+key("repaired")+`}`)
	assertRefusal(t, call(t, svc, "UpdateItem", `{`+key("repaired")+touch+`}`), unsupportedUpdatedKey)
	assertCancellation(t, call(t, svc, "TransactWriteItems", `{"TransactItems":[{"Update":{`+key("repaired")+touch+`}}]}`),
		"ValidationError", "One or more parameter values were invalid: Type mismatch for Index Key gk Expected: S Actual: N IndexName: g")

	mustCall(t, svc, "UpdateItem", `{`+key("repaired")+`,"UpdateExpression":"SET gk = :v","ExpressionAttributeValues":{":v":{"S":"x"}}}`)
	mustCall(t, svc, "UpdateItem", `{`+key("removed")+`,"UpdateExpression":"REMOVE gk"}`)
	mustCall(t, svc, "PutItem", `{"TableName":"t","Item":{"pk":{"S":"replaced"},"gk":{"S":"y"}}}`)
	mustCall(t, svc, "DeleteItem", `{`+key("deleted")+`}`)
	mustCall(t, svc, "TransactWriteItems", `{"TransactItems":[{"Delete":{`+key("transacted")+`}}]}`)

	got := readPage(t, svc, scanAction, `{"TableName":"t","IndexName":"g"}`)
	slices.Sort(got.items)

	if !slices.Equal(got.items, []string{"repaired", "replaced"}) {
		t.Errorf("Scan of the index = %v, want [repaired replaced]", got.items)
	}
}
