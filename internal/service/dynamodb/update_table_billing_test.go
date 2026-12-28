package dynamodb

import (
	"fmt"
	"testing"
)

const (
	provisionedFive = `"ProvisionedThroughput":{"ReadCapacityUnits":5,"WriteCapacityUnits":5}`

	// createProvisionedIndexed and createOnDemandIndexed create table "t" with
	// a global index "g" in either billing mode.
	createProvisionedIndexed = `{"TableName":"t",` + provisionedFive + `,
		"KeySchema":[{"AttributeName":"pk","KeyType":"HASH"}],
		"AttributeDefinitions":[{"AttributeName":"pk","AttributeType":"S"},{"AttributeName":"gk","AttributeType":"S"}],
		"GlobalSecondaryIndexes":[{"IndexName":"g","KeySchema":[{"AttributeName":"gk","KeyType":"HASH"}],
			"Projection":{"ProjectionType":"ALL"},` + provisionedFive + `}]}`
	createOnDemandIndexed = `{"TableName":"t","BillingMode":"PAY_PER_REQUEST",
		"KeySchema":[{"AttributeName":"pk","KeyType":"HASH"}],
		"AttributeDefinitions":[{"AttributeName":"pk","AttributeType":"S"},{"AttributeName":"gk","AttributeType":"S"}],
		"GlobalSecondaryIndexes":[{"IndexName":"g","KeySchema":[{"AttributeName":"gk","KeyType":"HASH"}],
			"Projection":{"ProjectionType":"ALL"}}]}`

	indexThroughput = `"GlobalSecondaryIndexUpdates":[{"Update":{"IndexName":"g",` + provisionedFive + `}}]`

	// bothFive is what describedThroughput writes when the table and its index
	// have provisionedFive.
	bothFive = "table 5/5, g 5/5"
)

// describedThroughput writes the read and write capacity that DescribeTable
// shows of table "t" and of each of its global indexes.
func describedThroughput(t *testing.T, svc *Service) string {
	t.Helper()

	table, _ := mustCall(t, svc, "DescribeTable", `{"TableName":"t"}`).body["Table"].(map[string]any)
	units := func(entry map[string]any) string {
		throughput, ok := entry["ProvisionedThroughput"].(map[string]any)
		if !ok {
			return "none"
		}

		return fmt.Sprint(throughput["ReadCapacityUnits"], "/", throughput["WriteCapacityUnits"])
	}

	text := "table " + units(table)
	indexes, _ := table["GlobalSecondaryIndexes"].([]any)

	for _, entry := range indexes {
		index, _ := entry.(map[string]any)
		text += fmt.Sprintf(", %v %s", index["IndexName"], units(index))
	}

	return text
}

// UpdateTable refuses a throughput that does not go with the billing mode the
// table ends up in, and a refused request changes nothing.
func TestUpdateTable_RefusedBillingModes(t *testing.T) {
	t.Parallel()

	const (
		invalid = "One or more parameter values were invalid: "
		neither = invalid + "Neither ReadCapacityUnits nor WriteCapacityUnits can be specified "
		onDeman = "when BillingMode is PAY_PER_REQUEST"
	)

	for _, tt := range []struct {
		name, create, members, want string
	}{
		{"on demand with a throughput", createProvisionedIndexed,
			`"BillingMode":"PAY_PER_REQUEST",` + provisionedFive, neither + onDeman},
		{"a throughput on an on-demand table", createOnDemandIndexed, provisionedFive, neither + onDeman},
		{"an index throughput on an on-demand table", createOnDemandIndexed, indexThroughput,
			neither + "for index: g " + onDeman},
		{"provisioned without a throughput", createOnDemandIndexed, `"BillingMode":"PROVISIONED",` + indexThroughput,
			invalid + "ReadCapacityUnits and WriteCapacityUnits must both be specified " +
				"when BillingMode is PROVISIONED"},
		{"provisioned without an index throughput", createOnDemandIndexed,
			`"BillingMode":"PROVISIONED",` + provisionedFive,
			invalid + "Both ReadCapacityUnits and WriteCapacityUnits must be specified for index: g"},
		{"no capacity", createProvisionedIndexed,
			`"ProvisionedThroughput":{"ReadCapacityUnits":0,"WriteCapacityUnits":5}`,
			invalid + "ReadCapacityUnits and WriteCapacityUnits must both be at least 1"},
	} {
		svc := newHandlerService(t)
		mustCall(t, svc, "CreateTable", tt.create)
		before := describedThroughput(t, svc)

		assertRefusal(t, call(t, svc, "UpdateTable", `{"TableName":"t",`+tt.members+`}`), tt.want)

		if after := describedThroughput(t, svc); after != before {
			t.Errorf("%s: throughput = %q after the refusal, want %q", tt.name, after, before)
		}
	}
}

// An on-demand table shows a throughput of 0, and a switch of the billing mode
// or a new throughput takes effect on the table and its indexes.
func TestUpdateTable_Throughput(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name, create, members, before, after string
	}{
		{"a new throughput without a billing mode", createProvisionedIndexed,
			`"ProvisionedThroughput":{"ReadCapacityUnits":10,"WriteCapacityUnits":20}`,
			bothFive, "table 10/20, g 5/5"},
		{"to on demand", createProvisionedIndexed, `"BillingMode":"PAY_PER_REQUEST"`,
			bothFive, "table 0/0, g 0/0"},
		{"to provisioned", createOnDemandIndexed, `"BillingMode":"PROVISIONED",` + provisionedFive + `,` + indexThroughput,
			"table 0/0, g 0/0", bothFive},
	} {
		svc := newHandlerService(t)
		mustCall(t, svc, "CreateTable", tt.create)

		if got := describedThroughput(t, svc); got != tt.before {
			t.Errorf("%s: before = %q, want %q", tt.name, got, tt.before)
		}

		mustCall(t, svc, "UpdateTable", `{"TableName":"t",`+tt.members+`}`)

		if got := describedThroughput(t, svc); got != tt.after {
			t.Errorf("%s: after = %q, want %q", tt.name, got, tt.after)
		}
	}
}
