package dynamodb

import (
	"strings"
	"testing"
)

const (
	// The texts DynamoDB was measured to answer.
	unusedName    = "Value provided in ExpressionAttributeNames unused in expressions: keys: {#u}"
	unusedValue   = "Value provided in ExpressionAttributeValues unused in expressions: keys: {:u}"
	idleNames     = "ExpressionAttributeNames can only be specified when using expressions"
	idleValues    = "ExpressionAttributeValues can only be specified when using expressions"
	writeEnvelope = "1 validation error detected: "

	extraName  = `"ExpressionAttributeNames":{"#u":"a"}`
	extraValue = `"ExpressionAttributeValues":{":u":{"S":"x"}}`
	noTable    = `"TableName":"absent"`
	ofKey      = `"Key":{"pk":{"S":"p"}}`
	ofItem     = `"Item":{"pk":{"S":"p"}}`
	exists     = `"ConditionExpression":"attribute_exists(pk)"`
)

// A name or value that no expression uses refuses the request before any table
// is looked up.
func TestPlaceholders_Unused(t *testing.T) {
	t.Parallel()

	svc := newKeyedService(t)
	object := func(members ...string) string { return `{` + strings.Join(members, ",") + `}` }
	transact := func(action string, members ...string) string {
		return `{"TransactItems":[{"` + action + `":` + object(members...) + `}]}`
	}

	const (
		keyed    = `"KeyConditionExpression":"pk = :v"`
		ofV      = `"ExpressionAttributeValues":{":v":{"S":"p"},":u":{"S":"x"}}`
		set      = `"UpdateExpression":"SET a = :v"`
		selected = `"ProjectionExpression":"pk"`
	)

	for _, tt := range []struct{ action, body, want string }{
		{putItemAction, object(noTable, ofItem, exists, extraValue), writeEnvelope + unusedValue},
		{deleteItemAction, object(noTable, ofKey, exists, extraName), writeEnvelope + unusedName},
		{updateItemAction, object(noTable, ofKey, set, ofV), writeEnvelope + unusedValue},
		{getItemAction, object(noTable, ofKey, selected, extraName), unusedName},
		{queryAction, object(noTable, keyed, ofV), unusedValue},
		{scanAction, object(noTable, `"FilterExpression":"attribute_exists(pk)"`, extraName), unusedName},
		{"BatchGetItem", `{"RequestItems":{"absent":` + object(`"Keys":[{"pk":{"S":"p"}}]`, selected, extraName) + `}}`,
			unusedName},
		{"TransactGetItems", transact("Get", noTable, ofKey, selected, extraName), unusedName},
		{transactWriteAction, transact("Put", noTable, ofItem, exists, extraValue), unusedValue},
		{transactWriteAction, transact("Update", noTable, ofKey, set, ofV), unusedValue},
		{transactWriteAction, transact("Delete", noTable, ofKey, exists, extraName), unusedName},
		{transactWriteAction, transact("ConditionCheck", noTable, ofKey, exists, extraValue), unusedValue},

		// Without an expression that could use them.
		{putItemAction, object(noTable, ofItem, extraValue), writeEnvelope + idleValues},
		{deleteItemAction, object(noTable, ofKey, extraName), writeEnvelope + idleNames},
		{updateItemAction, object(noTable, ofKey, extraValue), writeEnvelope + idleValues},
		{getItemAction, object(noTable, ofKey, extraName), idleNames},
		{scanAction, object(noTable, extraValue), idleValues},

		// A prefix of a longer placeholder is not a use of it.
		{scanAction, object(noTable, `"FilterExpression":"pk = :uu"`,
			`"ExpressionAttributeValues":{":uu":{"S":"p"},":u":{"S":"x"}}`), unusedValue},
	} {
		assertRefusal(t, call(t, svc, tt.action, tt.body), tt.want)
	}
}

// What uses its placeholders, or has a faulty expression, is not refused for
// them.
func TestPlaceholders_NotRefused(t *testing.T) {
	t.Parallel()

	svc := newKeyedService(t)

	// One name in each expression of the update.
	mustCall(t, svc, updateItemAction, `{"TableName":"t",`+ofKey+`,"UpdateExpression":"SET #a = :v",
		"ConditionExpression":"attribute_not_exists(#b)","ExpressionAttributeNames":{"#a":"m","#b":"n"},
		"ExpressionAttributeValues":{":v":{"M":{}}}}`)
	mustCall(t, svc, queryAction, `{"TableName":"t","KeyConditionExpression":"#k = :v","FilterExpression":"#f <> :w",
		"ProjectionExpression":"#p","ExpressionAttributeNames":{"#k":"pk","#f":"a","#p":"b"},
		"ExpressionAttributeValues":{":v":{"S":"p"},":w":{"S":"x"}}}`)
	// A transaction Put or Delete without a condition reads neither.
	mustCall(t, svc, transactWriteAction, `{"TransactItems":[{"Put":{"TableName":"t","Item":{"pk":{"S":"n"}},`+
		extraValue+`}}]}`)

	const faulty = `"ConditionExpression":"attribute_exists("`

	got := call(t, svc, putItemAction, `{"TableName":"t",`+ofItem+`,`+faulty+`,`+extraValue+`}`)
	assertRefusalOf(t, got, "PutItem", "Invalid ConditionExpression: Syntax error")

	got = call(t, svc, transactWriteAction, `{"TransactItems":[{"Put":{"TableName":"t",`+ofItem+`,`+faulty+`}},
		{"ConditionCheck":{"TableName":"t",`+ofKey+`,`+exists+`,`+extraValue+`}}]}`)
	assertRefusalOf(t, got, "TransactWriteItems", "Invalid ConditionExpression: Syntax error")
}
