package dynamodb

import (
	"encoding/json"
	"slices"
	"testing"
)

// newIndexReadService returns a service holding table "t" with a global index
// "g" on (gpk, gsk) and a local index "l" on (pk, lsk). Only a1 and b1 have
// both keys of "g", and only a1 the sort key of "l".
func newIndexReadService(t *testing.T) *Service {
	t.Helper()

	svc := newHandlerService(t)
	mustCall(t, svc, "CreateTable", `{"TableName":"t",
		"KeySchema":[{"AttributeName":"pk","KeyType":"HASH"},{"AttributeName":"sk","KeyType":"RANGE"}],
		"AttributeDefinitions":[{"AttributeName":"pk","AttributeType":"S"},{"AttributeName":"sk","AttributeType":"S"},
			{"AttributeName":"gpk","AttributeType":"S"},{"AttributeName":"gsk","AttributeType":"N"},
			{"AttributeName":"lsk","AttributeType":"S"}],
		"GlobalSecondaryIndexes":[{"IndexName":"g","Projection":{"ProjectionType":"ALL"},
			"KeySchema":[{"AttributeName":"gpk","KeyType":"HASH"},{"AttributeName":"gsk","KeyType":"RANGE"}]}],
		"LocalSecondaryIndexes":[{"IndexName":"l","Projection":{"ProjectionType":"ALL"},
			"KeySchema":[{"AttributeName":"pk","KeyType":"HASH"},{"AttributeName":"lsk","KeyType":"RANGE"}]}]}`)

	for _, item := range []string{
		`{"pk":{"S":"a"},"sk":{"S":"1"},"gpk":{"S":"g"},"gsk":{"N":"2"},"lsk":{"S":"x"}}`,
		`{"pk":{"S":"a"},"sk":{"S":"2"},"gpk":{"S":"g"}}`,
		`{"pk":{"S":"a"},"sk":{"S":"3"},"gsk":{"N":"3"}}`,
		`{"pk":{"S":"b"},"sk":{"S":"1"},"gpk":{"S":"g"},"gsk":{"N":"1"}}`,
	} {
		mustCall(t, svc, "PutItem", `{"TableName":"t","Item":`+item+`}`)
	}

	return svc
}

// page is one page of a Query or a Scan, with each item written as pk and sk.
type page struct {
	items   []string
	scanned int
	lastKey string
}

func readPage(t *testing.T, svc *Service, action, body string) page {
	t.Helper()

	got := mustCall(t, svc, action, body)

	encoded, err := json.Marshal(got.body)
	if err != nil {
		t.Fatal(err)
	}

	// The fields are named as the members of the answer are.
	var decoded struct {
		Items            []Item
		ScannedCount     int
		LastEvaluatedKey Item
	}

	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatal(err)
	}

	read := page{scanned: decoded.ScannedCount}

	for _, item := range decoded.Items {
		name := *item["pk"].S
		if sortKey := item["sk"].S; sortKey != nil {
			name += *sortKey
		}

		read.items = append(read.items, name)
	}

	if decoded.LastEvaluatedKey != nil {
		key, err := json.Marshal(decoded.LastEvaluatedKey)
		if err != nil {
			t.Fatal(err)
		}

		read.lastKey = string(key)
	}

	return read
}

func TestScan_IndexHoldsItemsWithItsKeys(t *testing.T) {
	t.Parallel()

	svc := newIndexReadService(t)

	for _, tt := range []struct {
		action, body string
		want         []string
	}{
		{scanAction, `{"TableName":"t","IndexName":"g"}`, []string{"b1", "a1"}},
		{scanAction, `{"TableName":"t","IndexName":"l"}`, []string{"a1"}},
		{queryAction, `{"TableName":"t","IndexName":"g","KeyConditionExpression":"gpk = :g",
			"ExpressionAttributeValues":{":g":{"S":"g"}}}`, []string{"b1", "a1"}},
	} {
		got := readPage(t, svc, tt.action, tt.body)
		if !slices.Equal(got.items, tt.want) || got.scanned != len(tt.want) {
			t.Errorf("%s %s = %v of %d, want %v", tt.action, tt.body, got.items, got.scanned, tt.want)
		}
	}
}

func TestScan_IndexPagesByIndexAndTableKeys(t *testing.T) {
	t.Parallel()

	svc := newIndexReadService(t)

	first := readPage(t, svc, "Scan", `{"TableName":"t","IndexName":"g","Limit":1}`)

	const wantKey = `{"gpk":{"S":"g"},"gsk":{"N":"1"},"pk":{"S":"b"},"sk":{"S":"1"}}`
	if !slices.Equal(first.items, []string{"b1"}) || first.lastKey != wantKey {
		t.Fatalf("first page = %v with key %s, want [b1] with %s", first.items, first.lastKey, wantKey)
	}

	second := readPage(t, svc, "Scan", `{"TableName":"t","IndexName":"g","ExclusiveStartKey":`+first.lastKey+`}`)
	if !slices.Equal(second.items, []string{"a1"}) || second.lastKey != "" {
		t.Errorf("second page = %v with key %s, want [a1] and no key", second.items, second.lastKey)
	}
}

func TestScan_IndexRefusesStartKeys(t *testing.T) {
	t.Parallel()

	svc := newIndexReadService(t)

	const refusal = "The provided starting key is invalid: The provided key element does not match the schema"

	for _, key := range []string{
		`{"pk":{"S":"b"},"sk":{"S":"1"}}`,
		`{"gpk":{"S":"g"},"gsk":{"N":"1"}}`,
		`{"gpk":{"S":"g"},"gsk":{"S":"1"},"pk":{"S":"b"},"sk":{"S":"1"}}`,
	} {
		assertRefusal(t, call(t, svc, "Scan", `{"TableName":"t","IndexName":"g","ExclusiveStartKey":`+key+`}`), refusal)
	}
}
