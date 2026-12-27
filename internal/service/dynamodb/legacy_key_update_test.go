package dynamodb

import "testing"

// An update that stores nothing is refused for a key attribute, whether or not
// the item exists.
func TestUpdateItem_AttributeUpdatesDeleteOfKey(t *testing.T) {
	t.Parallel()

	svc := newHandlerService(t)
	mustCall(t, svc, "CreateTable", `{"TableName":"t",
		"KeySchema":[{"AttributeName":"id","KeyType":"HASH"}],
		"AttributeDefinitions":[{"AttributeName":"id","AttributeType":"S"}]}`)
	mustCall(t, svc, "PutItem", `{"TableName":"t","Item":{"id":{"S":"here"}}}`)

	const refusal = "One or more parameter values were invalid: Cannot update key attribute id"

	for _, id := range []string{"here", "none"} {
		for _, update := range []string{
			`{"Action":"DELETE"}`,
			`{"Action":"DELETE","Value":{"SS":["a"]}}`,
		} {
			assertRefusal(t, call(t, svc, "UpdateItem",
				`{"TableName":"t","Key":{"id":{"S":"`+id+`"}},"AttributeUpdates":{"id":`+update+`}}`), refusal)
		}
	}

	if got := mustCall(t, svc, "GetItem", `{"TableName":"t","Key":{"id":{"S":"none"}}}`); got.body["Item"] != nil {
		t.Errorf("missing item = %v, want none", got.body["Item"])
	}
}
