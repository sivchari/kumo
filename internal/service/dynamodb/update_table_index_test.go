package dynamodb

import (
	"slices"
	"strings"
	"testing"
)

const (
	createKeyedTable = `{"TableName":"t",
		"KeySchema":[{"AttributeName":"pk","KeyType":"HASH"}],
		"AttributeDefinitions":[{"AttributeName":"pk","AttributeType":"S"}]}`

	createIndexG = `{"TableName":"t",
		"AttributeDefinitions":[{"AttributeName":"gpk","AttributeType":"S"}],
		"GlobalSecondaryIndexUpdates":[{"Create":{"IndexName":"g",
			"KeySchema":[{"AttributeName":"gpk","KeyType":"HASH"}],
			"Projection":{"ProjectionType":"KEYS_ONLY"},
			"ProvisionedThroughput":{"ReadCapacityUnits":1,"WriteCapacityUnits":1}}}]}`
)

// describedIndexes returns what DescribeTable shows of table "t": each global
// index with its read capacity, and the names of the attribute definitions.
func describedIndexes(t *testing.T, svc *Service) (map[string]float64, []string) {
	t.Helper()

	table, _ := mustCall(t, svc, "DescribeTable", `{"TableName":"t"}`).body["Table"].(map[string]any)

	indexes := map[string]float64{}
	listed, _ := table["GlobalSecondaryIndexes"].([]any)

	for _, entry := range listed {
		index, _ := entry.(map[string]any)
		name, _ := index["IndexName"].(string)
		throughput, _ := index["ProvisionedThroughput"].(map[string]any)
		indexes[name], _ = throughput["ReadCapacityUnits"].(float64)
	}

	definitions, _ := table["AttributeDefinitions"].([]any)
	defined := make([]string, 0, len(definitions))

	for _, entry := range definitions {
		definition, _ := entry.(map[string]any)
		name, _ := definition["AttributeName"].(string)
		defined = append(defined, name)
	}

	slices.Sort(defined)

	return indexes, defined
}

func assertIndexes(t *testing.T, svc *Service, when string, wantIndexes map[string]float64, wantDefined ...string) {
	t.Helper()

	indexes, defined := describedIndexes(t, svc)
	if len(indexes) != len(wantIndexes) || !slices.Equal(defined, wantDefined) {
		t.Fatalf("%s: indexes %v defining %v, want %v defining %v", when, indexes, defined, wantIndexes, wantDefined)
	}

	for name, capacity := range wantIndexes {
		if got, ok := indexes[name]; !ok || got != capacity {
			t.Fatalf("%s: indexes %v, want %v", when, indexes, wantIndexes)
		}
	}
}

func TestUpdateTable_GlobalSecondaryIndexUpdates(t *testing.T) {
	t.Parallel()

	svc := newHandlerService(t)
	mustCall(t, svc, "CreateTable", createKeyedTable)
	mustCall(t, svc, "PutItem", `{"TableName":"t","Item":{"pk":{"S":"1"},"gpk":{"S":"g"},"a":{"S":"x"}}}`)
	mustCall(t, svc, "PutItem", `{"TableName":"t","Item":{"pk":{"S":"2"}}}`)
	mustCall(t, svc, "PutItem", `{"TableName":"t","Item":{"pk":{"S":"3"},"gpk":{"N":"3"}}}`)

	mustCall(t, svc, "UpdateTable", createIndexG)
	assertIndexes(t, svc, "after Create", map[string]float64{"g": 1}, "gpk", "pk")

	// An existing item with another type of key is not in the new index.
	if got := readPage(t, svc, "Scan", `{"TableName":"t","IndexName":"g"}`); got.scanned != 1 {
		t.Fatalf("Scan of the new index read %d items, want 1", got.scanned)
	}

	mustCall(t, svc, "UpdateTable", `{"TableName":"t","GlobalSecondaryIndexUpdates":[{"Update":{"IndexName":"g",
		"ProvisionedThroughput":{"ReadCapacityUnits":5,"WriteCapacityUnits":5}}}]}`)
	assertIndexes(t, svc, "after Update", map[string]float64{"g": 5}, "gpk", "pk")

	mustCall(t, svc, "UpdateTable", `{"TableName":"t","GlobalSecondaryIndexUpdates":[{"Delete":{"IndexName":"g"}}]}`)
	assertIndexes(t, svc, "after Delete", map[string]float64{}, "pk")
	assertRefusal(t, call(t, svc, "Scan", `{"TableName":"t","IndexName":"g"}`),
		"The table does not have the specified index: g")
}

func TestUpdateTable_RefusedIndexUpdates(t *testing.T) {
	t.Parallel()

	svc := newHandlerService(t)
	mustCall(t, svc, "CreateTable", createKeyedTable)
	mustCall(t, svc, "UpdateTable", createIndexG)

	const create = `{"Create":{"IndexName":"h","KeySchema":[{"AttributeName":"gpk","KeyType":"HASH"}],
		"Projection":{"ProjectionType":"ALL"}}}`

	for _, tt := range []struct {
		name, updates, kind string
	}{
		{"an index that exists", `{"Create":{"IndexName":"g","KeySchema":[{"AttributeName":"gpk","KeyType":"HASH"}],
			"Projection":{"ProjectionType":"ALL"}}}`, errCodeValidation},
		{"an undefined key attribute", `{"Create":{"IndexName":"h","KeySchema":[{"AttributeName":"zz","KeyType":"HASH"}],
			"Projection":{"ProjectionType":"ALL"}}}`, errCodeValidation},
		{"two changes in one entry", `{"Create":{"IndexName":"h","KeySchema":[{"AttributeName":"gpk","KeyType":"HASH"}],
			"Projection":{"ProjectionType":"ALL"}},"Delete":{"IndexName":"g"}}`, errCodeValidation},
		{"two indexes at once", create + `,{"Delete":{"IndexName":"g"}}`, errCodeLimitExceeded},
		{"a missing index", `{"Delete":{"IndexName":"nothing"}}`, errCodeResourceNotFound},
	} {
		got := call(t, svc, "UpdateTable",
			`{"TableName":"t","TableClass":"STANDARD_INFREQUENT_ACCESS","GlobalSecondaryIndexUpdates":[`+tt.updates+`]}`)
		if kind, _ := got.body["__type"].(string); got.status != 400 || !strings.HasSuffix(kind, tt.kind) {
			t.Errorf("%s: %d %v, want %s", tt.name, got.status, got.body, tt.kind)
		}
	}

	assertRefusal(t, call(t, svc, "UpdateTable", `{"TableName":"t",
		"AttributeDefinitions":[{"AttributeName":"pk","AttributeType":"N"}],
		"GlobalSecondaryIndexUpdates":[{"Delete":{"IndexName":"g"}}]}`),
		"One or more parameter values were invalid: AttributeDefinitions cannot change the type of attribute pk")

	assertIndexes(t, svc, "after the refusals", map[string]float64{"g": 1}, "gpk", "pk")

	table, _ := mustCall(t, svc, "DescribeTable", `{"TableName":"t"}`).body["Table"].(map[string]any)
	class, _ := table["TableClassSummary"].(map[string]any)

	if class["TableClass"] != "STANDARD" {
		t.Errorf("a refused request changed the table class to %v", class["TableClass"])
	}
}

func TestUpdateTable_IndexUpdatesPersist(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	open := func() (*MemoryStorage, *Service) {
		storage := NewMemoryStorage("", WithDataDir(dir))

		return storage, New(storage)
	}

	storage, svc := open()
	mustCall(t, svc, "CreateTable", createKeyedTable)
	mustCall(t, svc, "UpdateTable", createIndexG)

	if err := storage.Close(); err != nil {
		t.Fatal(err)
	}

	storage, svc = open()

	t.Cleanup(func() { _ = storage.Close() })

	assertIndexes(t, svc, "after reopening", map[string]float64{"g": 1}, "gpk", "pk")
}
