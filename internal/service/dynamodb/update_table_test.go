package dynamodb

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
)

const (
	provisionedFive = `"ProvisionedThroughput":{"ReadCapacityUnits":5,"WriteCapacityUnits":5}`

	// createProvisionedIndexed and createOnDemandIndexed create the tables "t"
	// and "d", each with the global index "g".
	createProvisionedIndexed = `{"TableName":"t",` + provisionedFive + `,
		"KeySchema":[{"AttributeName":"pk","KeyType":"HASH"}],
		"AttributeDefinitions":[{"AttributeName":"pk","AttributeType":"S"},{"AttributeName":"gpk","AttributeType":"S"}],
		"GlobalSecondaryIndexes":[{"IndexName":"g","KeySchema":[{"AttributeName":"gpk","KeyType":"HASH"}],
			"Projection":{"ProjectionType":"ALL"},` + provisionedFive + `}]}`
	createOnDemandIndexed = `{"TableName":"d","BillingMode":"PAY_PER_REQUEST",
		"KeySchema":[{"AttributeName":"pk","KeyType":"HASH"}],
		"AttributeDefinitions":[{"AttributeName":"pk","AttributeType":"S"},{"AttributeName":"gpk","AttributeType":"S"}],
		"GlobalSecondaryIndexes":[{"IndexName":"g","KeySchema":[{"AttributeName":"gpk","KeyType":"HASH"}],
			"Projection":{"ProjectionType":"ALL"}}]}`

	indexThroughput = `"GlobalSecondaryIndexUpdates":[{"Update":{"IndexName":"g",` + provisionedFive + `}}]`
)

// describedCapacity writes the throughput that DescribeTable shows of the table
// and of each of its global indexes, and the table class.
func describedCapacity(t *testing.T, svc *Service, name string) string {
	t.Helper()

	table, _ := mustCall(t, svc, "DescribeTable", `{"TableName":"`+name+`"}`).body["Table"].(map[string]any)
	units := func(entry map[string]any) string {
		throughput, _ := entry["ProvisionedThroughput"].(map[string]any)

		return fmt.Sprint(throughput["ReadCapacityUnits"], "/", throughput["WriteCapacityUnits"])
	}

	class, _ := table["TableClassSummary"].(map[string]any)
	indexes, _ := table["GlobalSecondaryIndexes"].([]any)
	text := make([]string, 0, 2+len(indexes))
	text = append(text, fmt.Sprint(class["TableClass"]), "table "+units(table))

	for _, entry := range indexes {
		index, _ := entry.(map[string]any)
		text = append(text, fmt.Sprintf("%v %s", index["IndexName"], units(index)))
	}

	slices.Sort(text)

	return strings.Join(text, ", ")
}

// UpdateTable refuses a throughput that does not go with the billing mode the
// table ends up in, and a refused request changes nothing.
func TestUpdateTable_RefusedCapacity(t *testing.T) {
	t.Parallel()

	const (
		invalid = "One or more parameter values were invalid: "
		neither = invalid + "Neither ReadCapacityUnits nor WriteCapacityUnits can be specified "
		onDeman = "when BillingMode is PAY_PER_REQUEST"
		// The texts DynamoDB was measured to answer, at 5 and 5.
		sameTable = "The provisioned throughput for the table will not change. " +
			"The requested value equals the current value. " +
			"Current ReadCapacityUnits provisioned for the table: 5. Requested ReadCapacityUnits: 5. " +
			"Current WriteCapacityUnits provisioned for the table: 5. Requested WriteCapacityUnits: 5. " +
			"Refer to the Amazon DynamoDB Developer Guide for current limits and how to request higher limits."
		sameIndex = "The provisioned throughput for the index g will not change. " +
			"The requested value equals the current value. " +
			"Current ReadCapacityUnits provisioned for index g: 5. Requested ReadCapacityUnits: 5. " +
			"Current WriteCapacityUnits provisioned for index g: 5. Requested WriteCapacityUnits: 5. " +
			"Refer to the Amazon DynamoDB Developer Guide for current limits and how to request higher limits."
	)

	for _, tt := range []struct {
		name, table, members, want string
	}{
		{"on demand with a throughput", "t",
			`"BillingMode":"PAY_PER_REQUEST",` + provisionedFive, neither + onDeman},
		{"an index throughput beside a switch to on demand", "t",
			`"BillingMode":"PAY_PER_REQUEST",` + indexThroughput, neither + "for index: g " + onDeman},
		{"a throughput on an on-demand table", "d", provisionedFive, neither + onDeman},
		{"an index throughput on an on-demand table", "d", indexThroughput,
			invalid + "The only Updates for index: g when TableThroughputMode is PAY_PER_REQUEST " +
				"can be to OnDemandThroughput, WarmThroughput"},
		{"on-demand throughput on a provisioned index", "t",
			`"GlobalSecondaryIndexUpdates":[{"Update":{"IndexName":"g","OnDemandThroughput":{"MaxReadRequestUnits":100}}}]`,
			invalid + "MaxReadRequestUnits for OnDemandThroughput for index : g cannot be specified " +
				"when table BillingMode is PROVISIONED"},
		{"provisioned without a throughput", "d", `"BillingMode":"PROVISIONED",` + indexThroughput,
			invalid + "ReadCapacityUnits and WriteCapacityUnits must both be specified " +
				"when BillingMode is PROVISIONED"},
		{"provisioned without an index throughput", "d", `"BillingMode":"PROVISIONED",` + provisionedFive,
			invalid + "ProvisionedThroughput must be specified for index: g"},
		{"no capacity", "t", `"ProvisionedThroughput":{"ReadCapacityUnits":0,"WriteCapacityUnits":5}`,
			invalid + "ReadCapacityUnits and WriteCapacityUnits must both be at least 1"},
		{"the throughput the table has", "t", provisionedFive, sameTable},
		{"the throughput the index has", "t", indexThroughput, sameIndex},
	} {
		svc := newHandlerService(t)
		mustCall(t, svc, "CreateTable", createProvisionedIndexed)
		mustCall(t, svc, "CreateTable", createOnDemandIndexed)
		before := describedCapacity(t, svc, tt.table)

		got := call(t, svc, "UpdateTable", `{"TableName":"`+tt.table+`",`+tt.members+`}`)
		if got.message() != tt.want {
			t.Errorf("%s: answer = %d %v, want %q", tt.name, got.status, got.body, tt.want)
		}

		if after := describedCapacity(t, svc, tt.table); after != before {
			t.Errorf("%s: capacity = %q after the refusal, want %q", tt.name, after, before)
		}
	}
}

// An on-demand table shows a throughput of 0, and a switch of the billing mode
// or a new throughput takes effect on the table and its indexes.
func TestUpdateTable_Capacity(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name, create, table, members, want string
	}{
		{"a new throughput", createProvisionedIndexed, "t",
			`"ProvisionedThroughput":{"ReadCapacityUnits":10,"WriteCapacityUnits":20}`, "STANDARD, g 5/5, table 10/20"},
		{"to on demand", createProvisionedIndexed, "t",
			`"BillingMode":"PAY_PER_REQUEST"`, "STANDARD, g 0/0, table 0/0"},
		{"to provisioned", createOnDemandIndexed, "d",
			`"BillingMode":"PROVISIONED",` + provisionedFive + `,` + indexThroughput, "STANDARD, g 5/5, table 5/5"},
	} {
		svc := newHandlerService(t)
		mustCall(t, svc, "CreateTable", tt.create)
		mustCall(t, svc, "UpdateTable", `{"TableName":"`+tt.table+`",`+tt.members+`}`)

		if got := describedCapacity(t, svc, tt.table); got != tt.want {
			t.Errorf("%s: capacity = %q, want %q", tt.name, got, tt.want)
		}
	}
}

func TestUpdateTable_RefusedIndexUpdates(t *testing.T) {
	t.Parallel()

	const (
		gk       = `{"AttributeName":"gk","AttributeType":"S"}`
		capacity = `,"ProvisionedThroughput":{"ReadCapacityUnits":1,"WriteCapacityUnits":1}`
		invalid  = "One or more parameter values were invalid: "
		limit    = "Subscriber limit exceeded: Only 1 online index can be created or deleted simultaneously per table"
	)

	creation := func(name, projection, members string) string {
		return `{"Create":{"IndexName":"` + name + `","KeySchema":[{"AttributeName":"gk","KeyType":"HASH"}],` +
			`"Projection":{` + projection + `}` + members + `}}`
	}
	create := creation("h", `"ProjectionType":"ALL"`, capacity)
	undefined := invalid + "Some index key attributes are not defined in AttributeDefinitions: gk"

	svc := newHandlerService(t)
	mustCall(t, svc, "CreateTable", createProvisionedIndexed)
	mustCall(t, svc, "CreateTable", createOnDemandIndexed)
	before := describedCapacity(t, svc, "t")

	for _, tt := range []struct{ name, table, definitions, updates, kind, message string }{
		{"an index that exists", "t", gk, creation("g", `"ProjectionType":"ALL"`, capacity),
			errCodeValidation, invalid + "Duplicate index name: g"},
		{"an undefined key attribute", "t", "", create, errCodeValidation, undefined},
		{"an attribute declared twice", "t", gk + "," + gk, create,
			errCodeValidation, "Attribute Name is duplicated: gk"},
		{"no HASH element", "t", gk, strings.Replace(create, `"HASH"`, `"RANGE"`, 1),
			errCodeValidation, "Invalid KeySchema: The first KeySchemaElement is not a HASH key type"},
		{"INCLUDE naming nothing", "t", gk, creation("h", `"ProjectionType":"INCLUDE"`, capacity),
			errCodeValidation, invalid + "ProjectionType is INCLUDE, but NonKeyAttributes is not specified"},
		{"KEYS_ONLY naming attributes", "t", gk,
			creation("h", `"ProjectionType":"KEYS_ONLY","NonKeyAttributes":["a"]`, capacity),
			errCodeValidation, invalid + "ProjectionType is KEYS_ONLY, but NonKeyAttributes is specified"},
		{"no throughput on a provisioned table", "t", gk, creation("h", `"ProjectionType":"ALL"`, ""),
			errCodeValidation,
			invalid + "Both ReadCapacityUnits and WriteCapacityUnits must be specified for index: h"},
		{"throughput on an on-demand table", "d", gk, create, errCodeValidation,
			invalid + "Neither ReadCapacityUnits nor WriteCapacityUnits can be specified for index: h " +
				"when BillingMode is PAY_PER_REQUEST"},
		{"two changes in one entry", "t", gk, strings.TrimSuffix(create, "}") + `,"Delete":{"IndexName":"g"}}`,
			errCodeValidation, invalid + "A GlobalSecondaryIndexUpdate must have exactly one of Create, Update and Delete"},
		{"two updates of one index", "d", "",
			`{"Update":{"IndexName":"g","OnDemandThroughput":{"MaxReadRequestUnits":1}}},` +
				`{"Update":{"IndexName":"g","WarmThroughput":{"ReadUnitsPerSecond":13000}}}`,
			errCodeValidation, invalid + "Only one global secondary index update per index is allowed simultaneously. Index: g"},
		{"a create and a delete", "t", gk, create + `,{"Delete":{"IndexName":"g"}}`, errCodeLimitExceeded, limit},
		{"a missing index to delete", "t", "", `{"Delete":{"IndexName":"nothing"}}`, errCodeResourceNotFound,
			"Requested resource not found: Index nothing for table t"},
	} {
		got := call(t, svc, "UpdateTable", `{"TableName":"`+tt.table+`","TableClass":"STANDARD_INFREQUENT_ACCESS",
			"AttributeDefinitions":[`+tt.definitions+`],"GlobalSecondaryIndexUpdates":[`+tt.updates+`]}`)
		if kind, _ := got.body["__type"].(string); !strings.HasSuffix(kind, tt.kind) || got.message() != tt.message {
			t.Errorf("%s: %d %v, want %s %q", tt.name, got.status, got.body, tt.kind, tt.message)
		}
	}

	if after := describedCapacity(t, svc, "t"); after != before {
		t.Errorf("table = %q after the refusals, want %q", after, before)
	}
}

// A table takes 20 global and 5 local secondary indexes.
func TestCreateTable_IndexLimits(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		member string
		limit  int
		want   string
	}{
		{"GlobalSecondaryIndexes", 20, "GlobalSecondaryIndex count exceeds the per-table limit of 20"},
		{"LocalSecondaryIndexes", 5, "Number of LocalSecondaryIndexes exceeds per-table limit of 5"},
	} {
		create := func(count int) answer {
			indexes := make([]string, count)
			for i := range indexes {
				indexes[i] = fmt.Sprintf(`{"IndexName":"i%02d","KeySchema":[{"AttributeName":"pk","KeyType":"HASH"},`+
					`{"AttributeName":"a","KeyType":"RANGE"}],"Projection":{"ProjectionType":"KEYS_ONLY"}}`, i)
			}

			return call(t, newHandlerService(t), "CreateTable", `{"TableName":"t","BillingMode":"PAY_PER_REQUEST",
				"KeySchema":[{"AttributeName":"pk","KeyType":"HASH"},{"AttributeName":"sk","KeyType":"RANGE"}],
				"AttributeDefinitions":[{"AttributeName":"pk","AttributeType":"S"},{"AttributeName":"sk","AttributeType":"S"},
					{"AttributeName":"a","AttributeType":"S"}],
				"`+tt.member+`":[`+strings.Join(indexes, ",")+`]}`)
		}

		assertRefusal(t, create(tt.limit+1), "One or more parameter values were invalid: "+tt.want)

		if got := create(tt.limit); got.status != http.StatusOK {
			t.Errorf("CreateTable with %d %s = %d %v", tt.limit, tt.member, got.status, got.body)
		}
	}
}
