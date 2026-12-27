package dynamodb

import (
	"slices"
	"testing"
)

// An empty string or binary value is no key, so an index built over items that
// already hold one leaves them out.
func TestIndexRead_EmptyKeyValue(t *testing.T) {
	t.Parallel()

	svc := newHandlerService(t)
	mustCall(t, svc, "CreateTable", createKeyedTable)

	for _, item := range []string{
		`{"pk":{"S":"keyed"},"gk":{"S":"x"},"bk":{"B":"AQ=="}}`,
		`{"pk":{"S":"empty"},"gk":{"S":""},"bk":{"B":""}}`,
	} {
		mustCall(t, svc, "PutItem", `{"TableName":"t","Item":`+item+`}`)
	}

	for _, index := range []struct{ name, attribute, typ string }{{"s", "gk", "S"}, {"b", "bk", "B"}} {
		mustCall(t, svc, "UpdateTable", `{"TableName":"t",
			"AttributeDefinitions":[{"AttributeName":"`+index.attribute+`","AttributeType":"`+index.typ+`"}],
			"GlobalSecondaryIndexUpdates":[{"Create":{"IndexName":"`+index.name+`",
				"KeySchema":[{"AttributeName":"`+index.attribute+`","KeyType":"HASH"}],
				"Projection":{"ProjectionType":"ALL"},
				"ProvisionedThroughput":{"ReadCapacityUnits":1,"WriteCapacityUnits":1}}}]}`)

		got := readPage(t, svc, scanAction, `{"TableName":"t","IndexName":"`+index.name+`"}`)
		if !slices.Equal(got.items, []string{"keyed"}) {
			t.Errorf("Scan of index %s = %v, want [keyed]", index.name, got.items)
		}
	}
}

// CreateTable accepts an index keyed by an attribute it does not define. Such
// an index holds the items that have the attribute, whatever its type.
func TestIndexRead_UndefinedKeyAttribute(t *testing.T) {
	t.Parallel()

	svc := newHandlerService(t)
	mustCall(t, svc, "CreateTable", `{"TableName":"t",
		"KeySchema":[{"AttributeName":"pk","KeyType":"HASH"}],
		"AttributeDefinitions":[{"AttributeName":"pk","AttributeType":"S"}],
		"GlobalSecondaryIndexes":[{"IndexName":"g","Projection":{"ProjectionType":"ALL"},
			"KeySchema":[{"AttributeName":"gk","KeyType":"HASH"}]}]}`)
	mustCall(t, svc, "PutItem", `{"TableName":"t","Item":{"pk":{"S":"keyed"},"gk":{"N":"1"}}}`)
	mustCall(t, svc, "PutItem", `{"TableName":"t","Item":{"pk":{"S":"other"}}}`)

	got := readPage(t, svc, scanAction, `{"TableName":"t","IndexName":"g"}`)
	if !slices.Equal(got.items, []string{"keyed"}) {
		t.Errorf("Scan = %v, want [keyed]", got.items)
	}
}
