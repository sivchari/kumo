package dynamodb

import "testing"

// newProjectedIndexService returns a service holding table "t" with a
// KEYS_ONLY global index "k", a global index "i" that also projects "a", and a
// local index "l".
func newProjectedIndexService(t *testing.T) *Service {
	t.Helper()

	svc := newHandlerService(t)
	mustCall(t, svc, "CreateTable", `{"TableName":"t",
		"KeySchema":[{"AttributeName":"pk","KeyType":"HASH"},{"AttributeName":"sk","KeyType":"RANGE"}],
		"AttributeDefinitions":[{"AttributeName":"pk","AttributeType":"S"},{"AttributeName":"sk","AttributeType":"S"},
			{"AttributeName":"gpk","AttributeType":"S"}],
		"GlobalSecondaryIndexes":[
			{"IndexName":"k","KeySchema":[{"AttributeName":"gpk","KeyType":"HASH"}],
				"Projection":{"ProjectionType":"KEYS_ONLY"}},
			{"IndexName":"i","KeySchema":[{"AttributeName":"gpk","KeyType":"HASH"}],
				"Projection":{"ProjectionType":"INCLUDE","NonKeyAttributes":["a"]}}],
		"LocalSecondaryIndexes":[{"IndexName":"l","Projection":{"ProjectionType":"KEYS_ONLY"},
			"KeySchema":[{"AttributeName":"pk","KeyType":"HASH"},{"AttributeName":"gpk","KeyType":"RANGE"}]}]}`)
	mustCall(t, svc, "PutItem", `{"TableName":"t",
		"Item":{"pk":{"S":"p"},"sk":{"S":"1"},"gpk":{"S":"g"},"a":{"S":"x"},"b":{"S":"y"}}}`)

	return svc
}

const (
	queryOfG   = `"KeyConditionExpression":"gpk = :g","ExpressionAttributeValues":{":g":{"S":"g"}`
	legacyOfG  = `"KeyConditions":{"gpk":{"ComparisonOperator":"EQ","AttributeValueList":[{"S":"g"}]}}`
	filterOnly = `"FilterExpression":`
)

func TestIndexRead_FilterOnUnprojectedAttributes(t *testing.T) {
	t.Parallel()

	svc := newProjectedIndexService(t)
	refusal := func(index, names string) string {
		return "One or more parameter values were invalid: Secondary index " + index +
			" does not project one or more filter attributes: [" + names + "]"
	}

	for _, tt := range []struct {
		name, action, body, want string
	}{
		{"a query", queryAction, `"IndexName":"k",` + queryOfG + `,":x":{"S":"x"}},` + filterOnly + `"a = :x"`,
			refusal("k", "a")},
		{"two attributes", scanAction, `"IndexName":"k",` + filterOnly + `"size(b) > size(a) AND attribute_exists(a)"`,
			refusal("k", "a, b")},
		{"a name placeholder", scanAction, `"IndexName":"i",` + filterOnly + `"attribute_exists(#n)",
			"ExpressionAttributeNames":{"#n":"b"}`, refusal("i", "b")},
		{"QueryFilter", queryAction, `"IndexName":"k",` + legacyOfG +
			`,"QueryFilter":{"a":{"ComparisonOperator":"NOT_NULL"}}`, refusal("k", "a")},
		{"ScanFilter", scanAction, `"IndexName":"k","ScanFilter":{"a":{"ComparisonOperator":"NOT_NULL"}}`,
			refusal("k", "a")},
		{"before ALL_ATTRIBUTES", scanAction, `"IndexName":"k","Select":"ALL_ATTRIBUTES",` +
			filterOnly + `"attribute_exists(a)"`, refusal("k", "a")},
		{"with COUNT", scanAction, `"IndexName":"k","Select":"COUNT",` + filterOnly + `"attribute_exists(a)"`,
			refusal("k", "a")},
		{"a projected attribute", scanAction, `"IndexName":"i",` + filterOnly + `"attribute_exists(a)"`, ""},
		{"a key of the table", scanAction, `"IndexName":"k",` + filterOnly + `"attribute_exists(sk)"`, ""},
		{"a local index", scanAction, `"IndexName":"l",` + filterOnly + `"attribute_exists(b)"`, ""},
		{"the table", scanAction, filterOnly + `"attribute_exists(b)"`, ""},
	} {
		got := call(t, svc, tt.action, `{"TableName":"t",`+tt.body+`}`)
		if got.message() != tt.want {
			t.Errorf("%s: %d %v, want %q", tt.name, got.status, got.body, tt.want)
		}
	}
}

func TestIndexRead_ConsistentRead(t *testing.T) {
	t.Parallel()

	svc := newProjectedIndexService(t)

	const refusal = "Consistent reads are not supported on global secondary indexes"

	for _, tt := range []struct {
		action, body, want string
	}{
		{queryAction, `"IndexName":"k","ConsistentRead":true,` + queryOfG + `}`, refusal},
		{scanAction, `"IndexName":"i","ConsistentRead":true`, refusal},
		{scanAction, `"IndexName":"i","ConsistentRead":false`, ""},
		{scanAction, `"IndexName":"l","ConsistentRead":true`, ""},
		{scanAction, `"ConsistentRead":true`, ""},
	} {
		got := call(t, svc, tt.action, `{"TableName":"t",`+tt.body+`}`)
		if got.message() != tt.want {
			t.Errorf("%s %s: %d %v, want %q", tt.action, tt.body, got.status, got.body, tt.want)
		}
	}
}
