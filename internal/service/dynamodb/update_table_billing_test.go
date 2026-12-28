package dynamodb

import (
	"errors"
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
		name, create, members, want string
	}{
		{"on demand with a throughput", createProvisionedIndexed,
			`"BillingMode":"PAY_PER_REQUEST",` + provisionedFive, neither + onDeman},
		{"a throughput on an on-demand table", createOnDemandIndexed, provisionedFive, neither + onDeman},
		{"an index throughput beside a switch to on demand", createProvisionedIndexed,
			`"BillingMode":"PAY_PER_REQUEST",` + indexThroughput, neither + "for index: g " + onDeman},
		{"an index throughput on an on-demand table", createOnDemandIndexed, indexThroughput,
			invalid + "The only Updates for index: g when TableThroughputMode is PAY_PER_REQUEST " +
				"can be to OnDemandThroughput, WarmThroughput"},
		{"provisioned without a throughput", createOnDemandIndexed, `"BillingMode":"PROVISIONED",` + indexThroughput,
			invalid + "ReadCapacityUnits and WriteCapacityUnits must both be specified " +
				"when BillingMode is PROVISIONED"},
		{"provisioned without an index throughput", createOnDemandIndexed,
			`"BillingMode":"PROVISIONED",` + provisionedFive,
			invalid + "ProvisionedThroughput must be specified for index: g"},
		{"no capacity", createProvisionedIndexed,
			`"ProvisionedThroughput":{"ReadCapacityUnits":0,"WriteCapacityUnits":5}`,
			invalid + "ReadCapacityUnits and WriteCapacityUnits must both be at least 1"},
		{"the throughput the table has", createProvisionedIndexed, provisionedFive, sameTable},
		{"the throughput the table has, naming the billing mode", createProvisionedIndexed,
			`"BillingMode":"PROVISIONED",` + provisionedFive, sameTable},
		{"the throughput the index has", createProvisionedIndexed, indexThroughput, sameIndex},
		{"the table unchanged beside a new index throughput", createProvisionedIndexed,
			provisionedFive + `,"GlobalSecondaryIndexUpdates":[{"Update":{"IndexName":"g",` +
				`"ProvisionedThroughput":{"ReadCapacityUnits":10,"WriteCapacityUnits":10}}}]`, sameTable},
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

// A snapshot can hold an on-demand table that still stores a throughput. The
// table and its index have none all the same: a switch to provisioned capacity
// needs both, and takes the stored values as new ones.
func TestUpdateTable_ThroughputStoredOnDemand(t *testing.T) {
	t.Parallel()

	five := ProvisionedThroughput{ReadCapacityUnits: 5, WriteCapacityUnits: 5}
	stale := &Table{
		Name: "t", BillingMode: billingModePayPerRequest, ProvisionedThroughput: &five,
		GlobalSecondaryIndexes: []GlobalSecondaryIndex{{IndexName: "g", ProvisionedThroughput: &five}},
	}
	switching := &UpdateTableRequest{BillingMode: billingModeProvisioned, ProvisionedThroughput: &five}

	const want = "One or more parameter values were invalid: ProvisionedThroughput must be specified for index: g"

	var refused *TableError
	if _, err := updatedCapacityAndIndexes(stale, switching); !errors.As(err, &refused) || refused.Message != want {
		t.Errorf("without an index throughput: err = %v, want %q", err, want)
	}

	switching.GlobalSecondaryIndexUpdates = []GlobalSecondaryIndexUpdate{{
		Update: &GlobalSecondaryIndexChange{IndexName: "g", ProvisionedThroughput: &five},
	}}
	if _, err := updatedCapacityAndIndexes(stale, switching); err != nil {
		t.Errorf("with the stored values: %v", err)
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
		{"only the write capacity changes", createProvisionedIndexed,
			`"ProvisionedThroughput":{"ReadCapacityUnits":5,"WriteCapacityUnits":6}`,
			bothFive, "table 5/6, g 5/5"},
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
