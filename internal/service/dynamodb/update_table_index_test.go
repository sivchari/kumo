package dynamodb

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
)

const (
	createKeyedTable = `{"TableName":"t",
		"KeySchema":[{"AttributeName":"pk","KeyType":"HASH"}],
		"AttributeDefinitions":[{"AttributeName":"pk","AttributeType":"S"}]}`

	createOnDemandTable = `{"TableName":"d","BillingMode":"PAY_PER_REQUEST",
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
// index with its read capacity, and the attribute definitions as "name type".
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
		typ, _ := definition["AttributeType"].(string)
		defined = append(defined, name+" "+typ)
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
	assertIndexes(t, svc, "after Create", map[string]float64{"g": 1}, "gpk S", "pk S")

	// An existing item with another type of key is not in the new index.
	if got := readPage(t, svc, scanAction, `{"TableName":"t","IndexName":"g"}`); got.scanned != 1 {
		t.Fatalf("Scan of the new index read %d items, want 1", got.scanned)
	}

	mustCall(t, svc, "UpdateTable", `{"TableName":"t","GlobalSecondaryIndexUpdates":[{"Update":{"IndexName":"g",
		"ProvisionedThroughput":{"ReadCapacityUnits":5,"WriteCapacityUnits":5}}}]}`)
	assertIndexes(t, svc, "after Update", map[string]float64{"g": 5}, "gpk S", "pk S")

	mustCall(t, svc, "UpdateTable", `{"TableName":"t","GlobalSecondaryIndexUpdates":[{"Delete":{"IndexName":"g"}}]}`)
	assertIndexes(t, svc, "after Delete", map[string]float64{}, "pk S")
	assertRefusal(t, call(t, svc, scanAction, `{"TableName":"t","IndexName":"g"}`),
		"The table does not have the specified index: g")
}

// A request may declare an attribute that is already defined with another type,
// and definitions that no key uses. Neither is kept.
func TestUpdateTable_AttributeDefinitionsOfTheRequest(t *testing.T) {
	t.Parallel()

	svc := newHandlerService(t)
	mustCall(t, svc, "CreateTable", createKeyedTable)
	mustCall(t, svc, "UpdateTable", `{"TableName":"t",
		"AttributeDefinitions":[{"AttributeName":"pk","AttributeType":"N"},
			{"AttributeName":"gpk","AttributeType":"S"},{"AttributeName":"unused","AttributeType":"S"}],
		"GlobalSecondaryIndexUpdates":[{"Create":{"IndexName":"g",
			"KeySchema":[{"AttributeName":"gpk","KeyType":"HASH"}],"Projection":{"ProjectionType":"KEYS_ONLY"},
			"ProvisionedThroughput":{"ReadCapacityUnits":1,"WriteCapacityUnits":1}}}]}`)

	assertIndexes(t, svc, "after Create", map[string]float64{"g": 1}, "gpk S", "pk S")
}

// indexCreation returns a Create of an index "h" keyed by gk, with the members
// given in addition.
func indexCreation(members string) string {
	return `{"Create":{"IndexName":"h","KeySchema":[{"AttributeName":"gk","KeyType":"HASH"}]` + members + `}}`
}

// refusedIndexUpdate is a request UpdateTable refuses, for table with the given
// definitions and index updates.
type refusedIndexUpdate struct {
	name, table, definitions, updates, kind, message string
}

func refusedIndexUpdates() []refusedIndexUpdate {
	const (
		gk       = `{"AttributeName":"gk","AttributeType":"S"}`
		all      = `,"Projection":{"ProjectionType":"ALL"}`
		capacity = `,"ProvisionedThroughput":{"ReadCapacityUnits":1,"WriteCapacityUnits":1}`
		invalid  = "One or more parameter values were invalid: "
		limit    = "Subscriber limit exceeded: Only 1 online index can be created or deleted simultaneously per table"
		missing  = "Requested resource not found: Index nothing for table t"
		absent   = `{"Delete":{"IndexName":"nothing"}}`
	)

	create := indexCreation(all + capacity)
	undefined := invalid + "Some index key attributes are not defined in AttributeDefinitions: "

	return []refusedIndexUpdate{
		{"an index that exists", "t", gk, strings.Replace(create, `"h"`, `"g"`, 1),
			errCodeValidation, invalid + "Duplicate index name: g"},
		{"an undefined key attribute", "t", "", create, errCodeValidation, undefined + "gk"},
		{"a key of the table not declared again", "t", gk,
			`{"Create":{"IndexName":"h","KeySchema":[{"AttributeName":"pk","KeyType":"HASH"},
				{"AttributeName":"gk","KeyType":"RANGE"}]` + all + capacity + `}}`,
			errCodeValidation, undefined + "pk"},
		{"an attribute declared twice", "t", gk + `,{"AttributeName":"gk","AttributeType":"N"}`, create,
			errCodeValidation, "Attribute Name is duplicated: gk"},
		{"no HASH element", "t", gk, strings.Replace(create, `"HASH"`, `"RANGE"`, 1),
			errCodeValidation, "Invalid KeySchema: The first KeySchemaElement is not a HASH key type"},
		{"INCLUDE naming nothing", "t", gk, indexCreation(`,"Projection":{"ProjectionType":"INCLUDE"}` + capacity),
			errCodeValidation, invalid + "ProjectionType is INCLUDE, but NonKeyAttributes is not specified"},
		{"KEYS_ONLY naming attributes", "t", gk,
			indexCreation(`,"Projection":{"ProjectionType":"KEYS_ONLY","NonKeyAttributes":["a"]}` + capacity),
			errCodeValidation, invalid + "ProjectionType is KEYS_ONLY, but NonKeyAttributes is specified"},
		{"no throughput on a provisioned table", "t", gk, indexCreation(all), errCodeValidation,
			invalid + "Both ReadCapacityUnits and WriteCapacityUnits must be specified for index: h"},
		{"throughput on an on-demand table", "d", gk, create, errCodeValidation,
			invalid + "Neither ReadCapacityUnits nor WriteCapacityUnits can be specified for index: h " +
				"when BillingMode is PAY_PER_REQUEST"},
		{"two changes in one entry", "t", gk, strings.TrimSuffix(create, "}") + `,"Delete":{"IndexName":"g"}}`,
			errCodeValidation, invalid + "A GlobalSecondaryIndexUpdate must have exactly one of Create, Update and Delete"},
		{"a create and a delete", "t", gk, create + `,{"Delete":{"IndexName":"g"}}`, errCodeLimitExceeded, limit},
		{"two deletes of nothing", "t", "", absent + "," + absent, errCodeLimitExceeded, limit},
		{"a missing index to delete", "t", "", absent, errCodeResourceNotFound, missing},
		{"a missing index to update", "t", "", `{"Update":{"IndexName":"nothing"}}`, errCodeResourceNotFound, missing},
	}
}

func TestUpdateTable_RefusedIndexUpdates(t *testing.T) {
	t.Parallel()

	svc := newHandlerService(t)
	mustCall(t, svc, "CreateTable", createKeyedTable)
	mustCall(t, svc, "UpdateTable", createIndexG)
	mustCall(t, svc, "CreateTable", createOnDemandTable)

	for _, tt := range refusedIndexUpdates() {
		got := call(t, svc, "UpdateTable", `{"TableName":"`+tt.table+`","TableClass":"STANDARD_INFREQUENT_ACCESS",
			"AttributeDefinitions":[`+tt.definitions+`],"GlobalSecondaryIndexUpdates":[`+tt.updates+`]}`)
		if kind, _ := got.body["__type"].(string); !strings.HasSuffix(kind, tt.kind) || got.message() != tt.message {
			t.Errorf("%s: %d %v, want %s %q", tt.name, got.status, got.body, tt.kind, tt.message)
		}
	}

	assertIndexes(t, svc, "after the refusals", map[string]float64{"g": 1}, "gpk S", "pk S")

	table, _ := mustCall(t, svc, "DescribeTable", `{"TableName":"t"}`).body["Table"].(map[string]any)
	class, _ := table["TableClassSummary"].(map[string]any)

	if class["TableClass"] != "STANDARD" {
		t.Errorf("a refused request changed the table class to %v", class["TableClass"])
	}
}

// The index of an on-demand table takes only its on-demand and warm
// throughput, and one request updates an index once.
func TestUpdateTable_OnDemandIndexUpdates(t *testing.T) {
	t.Parallel()

	svc := newHandlerService(t)
	mustCall(t, svc, "CreateTable", createOnDemandIndexed)

	const (
		only = "One or more parameter values were invalid: The only Updates for index: g " +
			"when TableThroughputMode is PAY_PER_REQUEST can be to OnDemandThroughput, WarmThroughput"
		once = "One or more parameter values were invalid: " +
			"Only one global secondary index update per index is allowed simultaneously. Index: g"

		onDemand = `{"Update":{"IndexName":"g","OnDemandThroughput":{"MaxReadRequestUnits":100}}}`
		warm     = `{"Update":{"IndexName":"g","WarmThroughput":{"ReadUnitsPerSecond":13000}}}`
		bare     = `{"Update":{"IndexName":"g"}}`
	)

	update := func(members, updates string) answer {
		return call(t, svc, "UpdateTable", `{"TableName":"t",`+members+`"GlobalSecondaryIndexUpdates":[`+updates+`]}`)
	}
	provisioned := `{"Update":{"IndexName":"g",` + provisionedFive + `}}`

	for _, members := range []string{"", `"BillingMode":"PAY_PER_REQUEST",`} {
		assertRefusal(t, update(members, provisioned), only)
		assertRefusal(t, update(members, bare), only)
		assertRefusal(t, update(members, onDemand+","+warm), once)
	}

	mustCall(t, svc, "UpdateTable", `{"TableName":"t","GlobalSecondaryIndexUpdates":[`+onDemand+`]}`)
	mustCall(t, svc, "UpdateTable", `{"TableName":"t","GlobalSecondaryIndexUpdates":[`+warm+`]}`)

	// Switching to provisioned capacity takes the throughput of the index.
	mustCall(t, svc, "UpdateTable", `{"TableName":"t","BillingMode":"PROVISIONED",`+provisionedFive+`,`+
		indexThroughput+`}`)
	assertRefusal(t, update("", provisioned+","+provisioned), once)
}

// The index of a provisioned table takes no on-demand throughput.
func TestUpdateTable_ProvisionedIndexOnDemandThroughput(t *testing.T) {
	t.Parallel()

	svc := newHandlerService(t)
	mustCall(t, svc, "CreateTable", createProvisionedIndexed)

	refusal := func(member string) string {
		return "One or more parameter values were invalid: " + member +
			" for OnDemandThroughput for index : g cannot be specified when table BillingMode is PROVISIONED"
	}
	update := func(members, throughput string) answer {
		return call(t, svc, "UpdateTable", `{"TableName":"t",`+members+
			`"GlobalSecondaryIndexUpdates":[{"Update":{"IndexName":"g","OnDemandThroughput":`+throughput+`}}]}`)
	}

	const (
		both  = `{"MaxReadRequestUnits":100,"MaxWriteRequestUnits":100}`
		write = `{"MaxWriteRequestUnits":100}`
	)

	for _, members := range []string{"", `"BillingMode":"PROVISIONED",`} {
		assertRefusal(t, update(members, both), refusal("MaxReadRequestUnits"))
		assertRefusal(t, update(members, write), refusal("MaxWriteRequestUnits"))
	}

	// An index of a table that switches to on demand takes it.
	if got := update(`"BillingMode":"PAY_PER_REQUEST",`, both); got.status != http.StatusOK {
		t.Fatalf("beside a switch to on demand = %d %v", got.status, got.body)
	}
}

// A table takes 20 global secondary indexes, from CreateTable and UpdateTable
// together.
func TestGlobalSecondaryIndexLimit(t *testing.T) {
	t.Parallel()

	svc := newHandlerService(t)
	create := func(count int) answer {
		indexes := make([]string, count)
		for i := range indexes {
			indexes[i] = fmt.Sprintf(`{"IndexName":"g%02d","KeySchema":[{"AttributeName":"gk","KeyType":"HASH"}],`+
				`"Projection":{"ProjectionType":"KEYS_ONLY"}}`, i)
		}

		return call(t, svc, "CreateTable", `{"TableName":"t","BillingMode":"PAY_PER_REQUEST",
			"KeySchema":[{"AttributeName":"pk","KeyType":"HASH"}],
			"AttributeDefinitions":[{"AttributeName":"pk","AttributeType":"S"},{"AttributeName":"gk","AttributeType":"S"}],
			"GlobalSecondaryIndexes":[`+strings.Join(indexes, ",")+`]}`)
	}

	const tooMany = "One or more parameter values were invalid: GlobalSecondaryIndex count exceeds the per-table limit of 20"

	assertRefusal(t, create(21), tooMany)

	if got := create(20); got.status != http.StatusOK {
		t.Fatalf("CreateTable with 20 indexes = %d %v", got.status, got.body)
	}

	got := call(t, svc, "UpdateTable", `{"TableName":"t",
		"AttributeDefinitions":[{"AttributeName":"gk","AttributeType":"S"}],
		"GlobalSecondaryIndexUpdates":[`+indexCreation(`,"Projection":{"ProjectionType":"ALL"}`)+`]}`)

	const full = "Subscriber limit exceeded: Number of global secondary indexes exceeds per-table limit of 20"

	if kind, _ := got.body["__type"].(string); !strings.HasSuffix(kind, errCodeLimitExceeded) || got.message() != full {
		t.Errorf("the 21st index = %d %v, want %s %q", got.status, got.body, errCodeLimitExceeded, full)
	}

	// The count of indexes refuses CreateTable ahead of the table it names.
	assertRefusal(t, create(21), tooMany)
}

// A table takes 5 local secondary indexes.
func TestLocalSecondaryIndexLimit(t *testing.T) {
	t.Parallel()

	svc := newHandlerService(t)
	create := func(count int) answer {
		indexes := make([]string, count)
		for i := range indexes {
			indexes[i] = fmt.Sprintf(`{"IndexName":"l%d","KeySchema":[{"AttributeName":"pk","KeyType":"HASH"},`+
				`{"AttributeName":"a","KeyType":"RANGE"}],"Projection":{"ProjectionType":"KEYS_ONLY"}}`, i)
		}

		return call(t, svc, "CreateTable", `{"TableName":"t","BillingMode":"PAY_PER_REQUEST",
			"KeySchema":[{"AttributeName":"pk","KeyType":"HASH"},{"AttributeName":"sk","KeyType":"RANGE"}],
			"AttributeDefinitions":[{"AttributeName":"pk","AttributeType":"S"},{"AttributeName":"sk","AttributeType":"S"},
				{"AttributeName":"a","AttributeType":"S"}],
			"LocalSecondaryIndexes":[`+strings.Join(indexes, ",")+`]}`)
	}

	assertRefusal(t, create(6),
		"One or more parameter values were invalid: Number of LocalSecondaryIndexes exceeds per-table limit of 5")

	if got := create(5); got.status != http.StatusOK {
		t.Fatalf("CreateTable with 5 indexes = %d %v", got.status, got.body)
	}
}

// The billing mode that UpdateTable switches to decides whether a new index
// takes a throughput, in the same request and in later ones.
func TestUpdateTable_BillingModeOfAnIndex(t *testing.T) {
	t.Parallel()

	svc := newHandlerService(t)
	mustCall(t, svc, "CreateTable", createKeyedTable)

	const toOnDemand = `"BillingMode":"PAY_PER_REQUEST",`

	mustCall(t, svc, "UpdateTable", `{"TableName":"t",`+toOnDemand+`
		"AttributeDefinitions":[{"AttributeName":"gk","AttributeType":"S"}],
		"GlobalSecondaryIndexUpdates":[`+indexCreation(`,"Projection":{"ProjectionType":"ALL"}`)+`]}`)

	table, _ := mustCall(t, svc, "DescribeTable", `{"TableName":"t"}`).body["Table"].(map[string]any)
	billing, _ := table["BillingModeSummary"].(map[string]any)

	if billing["BillingMode"] != billingModePayPerRequest {
		t.Errorf("billing mode = %v, want %s", billing["BillingMode"], billingModePayPerRequest)
	}

	mustCall(t, svc, "UpdateTable", `{"TableName":"t","GlobalSecondaryIndexUpdates":[{"Delete":{"IndexName":"h"}}]}`)
	mustCall(t, svc, "UpdateTable", `{"TableName":"t","BillingMode":"PROVISIONED",
		"ProvisionedThroughput":{"ReadCapacityUnits":2,"WriteCapacityUnits":2}}`)
	assertRefusal(t, call(t, svc, "UpdateTable", `{"TableName":"t",
		"AttributeDefinitions":[{"AttributeName":"gk","AttributeType":"S"}],
		"GlobalSecondaryIndexUpdates":[`+indexCreation(`,"Projection":{"ProjectionType":"ALL"}`)+`]}`),
		"One or more parameter values were invalid: "+
			"Both ReadCapacityUnits and WriteCapacityUnits must be specified for index: h")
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

	assertIndexes(t, svc, "after reopening", map[string]float64{"g": 1}, "gpk S", "pk S")
}
