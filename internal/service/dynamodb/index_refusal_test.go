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
		{"two attributes", queryAction, `"IndexName":"k",` + queryOfG + `},` + filterOnly +
			`"size(b) > size(a) AND attribute_exists(a)"`, refusal("k", "a, b")},
		{"a name placeholder", queryAction, `"IndexName":"i",` + queryOfG + `},` + filterOnly + `"attribute_exists(#n)",
			"ExpressionAttributeNames":{"#n":"b"}`, refusal("i", "b")},
		{"QueryFilter", queryAction, `"IndexName":"k",` + legacyOfG +
			`,"QueryFilter":{"a":{"ComparisonOperator":"NOT_NULL"}}`, refusal("k", "a")},
		{"before ALL_ATTRIBUTES", queryAction, `"IndexName":"k","Select":"ALL_ATTRIBUTES",` + queryOfG + `},` +
			filterOnly + `"attribute_exists(a)"`, refusal("k", "a")},
		{"with COUNT", queryAction, `"IndexName":"k","Select":"COUNT",` + queryOfG + `},` +
			filterOnly + `"attribute_exists(a)"`, refusal("k", "a")},
		// No measurement of the refusal for a local index is at hand.
		{"a query of a local index", queryAction, `"IndexName":"l","KeyConditionExpression":"pk = :p",
			"ExpressionAttributeValues":{":p":{"S":"p"}},` + filterOnly + `"attribute_exists(a)"`, refusal("l", "a")},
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

// A Scan of a local index reads the table items only when it returns what the
// index does not hold, and only then does its filter see it.
func TestIndexScan_LocalIndexFilterSeesWhatTheReadTakes(t *testing.T) {
	t.Parallel()

	svc := newProjectedIndexService(t)

	const equalsA = `"a = :x","ExpressionAttributeValues":{":x":{"S":"x"}}`

	for _, tt := range []struct {
		name, body string
		count      int
	}{
		{"nothing fetched", filterOnly + `"attribute_exists(b)"`, 0},
		{"nothing fetched, attribute_not_exists", filterOnly + `"attribute_not_exists(b)"`, 1},
		{"COUNT", `"Select":"COUNT",` + filterOnly + `"attribute_exists(b)"`, 0},
		{"a held attribute", `"ProjectionExpression":"sk",` + filterOnly + `"attribute_exists(b)"`, 0},
		{"an unheld attribute", `"ProjectionExpression":"b",` + filterOnly + `"attribute_exists(b)"`, 1},
		{"another unheld attribute", `"ProjectionExpression":"b",` + filterOnly + equalsA, 1},
		{"ALL_ATTRIBUTES", `"Select":"ALL_ATTRIBUTES",` + filterOnly + equalsA, 1},
		{"AttributesToGet", `"AttributesToGet":["b"],"ScanFilter":{"a":{"ComparisonOperator":"NOT_NULL"}}`, 1},
	} {
		got := call(t, svc, scanAction, `{"TableName":"t","IndexName":"l",`+tt.body+`}`)
		count, _ := got.body["Count"].(float64)

		if got.message() != "" || int(count) != tt.count {
			t.Errorf("%s: %d %v, want Count %d", tt.name, got.status, got.body, tt.count)
		}
	}
}

// A Scan of a global index accepts a filter on an attribute the index does not
// project, and finds no such attribute in its entries.
func TestIndexScan_FilterSeesOnlyWhatTheIndexHolds(t *testing.T) {
	t.Parallel()

	svc := newProjectedIndexService(t)

	for _, tt := range []struct {
		name, body string
		count      int
	}{
		{"an equality", `"IndexName":"k",` + filterOnly + `"a = :x","ExpressionAttributeValues":{":x":{"S":"x"}}`, 0},
		{"attribute_exists", `"IndexName":"k",` + filterOnly + `"size(b) > size(a) AND attribute_exists(a)"`, 0},
		{"attribute_not_exists", `"IndexName":"k",` + filterOnly + `"attribute_not_exists(a)"`, 1},
		{"a name placeholder", `"IndexName":"i",` + filterOnly + `"attribute_not_exists(#n)",
			"ExpressionAttributeNames":{"#n":"b"}`, 1},
		{"a projected attribute", `"IndexName":"i",` + filterOnly + `"attribute_exists(a)"`, 1},
		{"with COUNT", `"IndexName":"k","Select":"COUNT",` + filterOnly + `"attribute_exists(a)"`, 0},
		// ScanFilter is taken to see what a FilterExpression sees; this is an
		// analogy, not a measurement.
		{"ScanFilter NOT_NULL", `"IndexName":"k","ScanFilter":{"a":{"ComparisonOperator":"NOT_NULL"}}`, 0},
		{"ScanFilter NULL", `"IndexName":"k","ScanFilter":{"a":{"ComparisonOperator":"NULL"}}`, 1},
	} {
		got := call(t, svc, scanAction, `{"TableName":"t",`+tt.body+`}`)
		count, _ := got.body["Count"].(float64)
		scanned, _ := got.body["ScannedCount"].(float64)

		if int(count) != tt.count || scanned != 1 {
			t.Errorf("%s: %d %v, want Count %d of 1 scanned", tt.name, got.status, got.body, tt.count)
		}
	}

	const selectAll = `{"TableName":"t","IndexName":"k","Select":"ALL_ATTRIBUTES",
		"FilterExpression":"attribute_exists(a)"}`

	assertRefusal(t, call(t, svc, scanAction, selectAll),
		"One or more parameter values were invalid: Select type ALL_ATTRIBUTES is not supported "+
			"for global secondary index k because its projection type is not ALL")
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
