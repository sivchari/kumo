//go:build integration

package integration

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/sivchari/golden"
)

// dynamoDBItem is an item or a key.
type dynamoDBItem = map[string]types.AttributeValue

func dynamoDBKeySchema(names ...string) []types.KeySchemaElement {
	keys := []types.KeySchemaElement{{AttributeName: aws.String(names[0]), KeyType: types.KeyTypeHash}}
	if len(names) > 1 {
		keys = append(keys, types.KeySchemaElement{AttributeName: aws.String(names[1]), KeyType: types.KeyTypeRange})
	}

	return keys
}

func dynamoDBStringDefinitions(names ...string) []types.AttributeDefinition {
	definitions := make([]types.AttributeDefinition, 0, len(names))
	for _, name := range names {
		definitions = append(definitions, types.AttributeDefinition{
			AttributeName: aws.String(name), AttributeType: types.ScalarAttributeTypeS,
		})
	}

	return definitions
}

// createIndexTable creates the table of input under a new name, deletes it
// after the test, and returns the name.
func createIndexTable(t *testing.T, client *dynamodb.Client, input *dynamodb.CreateTableInput) string {
	t.Helper()

	table := uniqueName("test-index")
	input.TableName = aws.String(table)

	if _, err := client.CreateTable(t.Context(), input); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteTable(context.Background(), &dynamodb.DeleteTableInput{TableName: aws.String(table)})
	})

	return table
}

func putDynamoDBItems(t *testing.T, client *dynamodb.Client, table string, items ...dynamoDBItem) {
	t.Helper()

	for _, item := range items {
		if _, err := client.PutItem(t.Context(), &dynamodb.PutItemInput{TableName: aws.String(table), Item: item}); err != nil {
			t.Fatal(err)
		}
	}
}

// indexedItem returns the item of partition "p" with the given sort key and,
// unless empty, the key attributes of the two indexes of newIndexReadTable.
func indexedItem(sk, gpk, lsk string) dynamoDBItem {
	item := dynamoDBItem{
		"pk": dynamoDBString("p"), "sk": dynamoDBString(sk),
		"a": dynamoDBString("a" + sk), "b": dynamoDBString("b" + sk),
	}
	if gpk != "" {
		item["gpk"], item["gsk"] = dynamoDBString(gpk), dynamoDBString(sk)
	}

	if lsk != "" {
		item["lsk"] = dynamoDBString(lsk)
	}

	return item
}

// newIndexReadTable creates a table with a global index "gsi" that also
// projects "a", and a KEYS_ONLY local index "lsi". One of its items is in
// neither index, and one in each only.
func newIndexReadTable(t *testing.T, client *dynamodb.Client) string {
	t.Helper()

	table := createIndexTable(t, client, &dynamodb.CreateTableInput{
		KeySchema:            dynamoDBKeySchema("pk", "sk"),
		AttributeDefinitions: dynamoDBStringDefinitions("pk", "sk", "gpk", "gsk", "lsk"),
		BillingMode:          types.BillingModePayPerRequest,
		GlobalSecondaryIndexes: []types.GlobalSecondaryIndex{{
			IndexName: aws.String("gsi"), KeySchema: dynamoDBKeySchema("gpk", "gsk"),
			Projection: &types.Projection{
				ProjectionType: types.ProjectionTypeInclude, NonKeyAttributes: []string{"a"},
			},
		}},
		LocalSecondaryIndexes: []types.LocalSecondaryIndex{{
			IndexName: aws.String("lsi"), KeySchema: dynamoDBKeySchema("pk", "lsk"),
			Projection: &types.Projection{ProjectionType: types.ProjectionTypeKeysOnly},
		}},
	})

	putDynamoDBItems(t, client, table,
		indexedItem("1", "g", "3"), indexedItem("2", "g", "2"), indexedItem("3", "g", ""),
		indexedItem("4", "", "1"), indexedItem("5", "", ""))

	return table
}

// pageText writes what one page of a Query or a Scan returned.
func pageText(count, scanned int32, items []dynamoDBItem, last dynamoDBItem) string {
	text := readText(count, scanned, items)
	if last != nil {
		text += ", next after {" + itemText(last) + "}"
	}

	return text
}

// indexReader records what reads of one table answer.
type indexReader struct {
	t      *testing.T
	client *dynamodb.Client
	table  string
	result map[string]string
}

func (r *indexReader) query(label string, input dynamodb.QueryInput) dynamoDBItem {
	r.t.Helper()

	input.TableName = aws.String(r.table)

	out, err := r.client.Query(r.t.Context(), &input)
	if err != nil {
		r.result[label] = dynamoDBOutcome(r.t, err)

		return nil
	}

	r.result[label] = pageText(out.Count, out.ScannedCount, out.Items, out.LastEvaluatedKey)

	return out.LastEvaluatedKey
}

func (r *indexReader) scan(label string, input dynamodb.ScanInput) dynamoDBItem {
	r.t.Helper()

	input.TableName = aws.String(r.table)

	out, err := r.client.Scan(r.t.Context(), &input)
	if err != nil {
		r.result[label] = dynamoDBOutcome(r.t, err)

		return nil
	}

	r.result[label] = pageText(out.Count, out.ScannedCount, out.Items, out.LastEvaluatedKey)

	return out.LastEvaluatedKey
}

// pages reads one entry at a time until there is no page left.
func (r *indexReader) pages(label string, read func(label string, start dynamoDBItem) dynamoDBItem) {
	r.t.Helper()

	var start dynamoDBItem

	for page := 1; page <= 10; page++ {
		start = read(fmt.Sprintf("%s, page %d", label, page), start)
		if start == nil {
			return
		}
	}

	r.t.Fatalf("%s: more pages than entries", label)
}

func TestDynamoDB_IndexReads(t *testing.T) {
	client := newDynamoDBClient(t)
	r := &indexReader{t: t, client: client, table: newIndexReadTable(t, client), result: map[string]string{}}

	gsi, lsi := aws.String("gsi"), aws.String("lsi")
	ofGroup := dynamoDBItem{":g": dynamoDBString("g")}
	ofPartition := dynamoDBItem{":p": dynamoDBString("p")}
	groupAnd := func(value string) dynamoDBItem {
		return dynamoDBItem{":g": dynamoDBString("g"), ":v": dynamoDBString(value)}
	}
	value := func(value string) dynamoDBItem { return dynamoDBItem{":v": dynamoDBString(value)} }
	onGSI := func(input dynamodb.QueryInput) dynamodb.QueryInput {
		input.IndexName, input.KeyConditionExpression = gsi, aws.String("gpk = :g")
		if input.ExpressionAttributeValues == nil {
			input.ExpressionAttributeValues = ofGroup
		}

		return input
	}
	onLSI := func(input dynamodb.QueryInput) dynamodb.QueryInput {
		input.IndexName, input.KeyConditionExpression = lsi, aws.String("pk = :p")
		input.ExpressionAttributeValues = ofPartition

		return input
	}

	r.query("GSI query", onGSI(dynamodb.QueryInput{}))
	r.query("GSI query with a projection", onGSI(dynamodb.QueryInput{ProjectionExpression: aws.String("sk, a")}))
	r.query("GSI query with a filter", onGSI(dynamodb.QueryInput{
		FilterExpression: aws.String("a = :v"), ExpressionAttributeValues: groupAnd("a2"),
	}))
	r.query("GSI query filtering an unprojected attribute", onGSI(dynamodb.QueryInput{
		FilterExpression: aws.String("b = :v"), ExpressionAttributeValues: groupAnd("b2"),
	}))
	r.query("GSI query naming an unprojected attribute", onGSI(dynamodb.QueryInput{
		ProjectionExpression: aws.String("b"),
	}))
	r.query("GSI query of all attributes", onGSI(dynamodb.QueryInput{Select: types.SelectAllAttributes}))
	r.query("GSI consistent query", onGSI(dynamodb.QueryInput{ConsistentRead: aws.Bool(true)}))
	r.query("GSI query backwards", onGSI(dynamodb.QueryInput{ScanIndexForward: aws.Bool(false), Limit: aws.Int32(1)}))

	r.scan("GSI scan", dynamodb.ScanInput{IndexName: gsi})
	r.scan("GSI scan with a filter", dynamodb.ScanInput{
		IndexName: gsi, FilterExpression: aws.String("a = :v"), ExpressionAttributeValues: value("a2"),
	})
	r.scan("GSI scan filtering an unprojected attribute", dynamodb.ScanInput{
		IndexName: gsi, FilterExpression: aws.String("b = :v"), ExpressionAttributeValues: value("b2"),
	})
	r.scan("GSI scan where the unprojected attribute is absent", dynamodb.ScanInput{
		IndexName: gsi, FilterExpression: aws.String("attribute_not_exists(b)"),
	})

	r.query("LSI query", onLSI(dynamodb.QueryInput{}))
	r.query("LSI query fetching an attribute", onLSI(dynamodb.QueryInput{ProjectionExpression: aws.String("sk, b")}))
	r.query("LSI query of all attributes", onLSI(dynamodb.QueryInput{Select: types.SelectAllAttributes}))
	r.query("LSI query filtering an unprojected attribute", dynamodb.QueryInput{
		IndexName: lsi, KeyConditionExpression: aws.String("pk = :p"), FilterExpression: aws.String("b = :v"),
		ExpressionAttributeValues: dynamoDBItem{":p": dynamoDBString("p"), ":v": dynamoDBString("b2")},
	})

	exists := aws.String("attribute_exists(b)")
	r.scan("LSI scan", dynamodb.ScanInput{IndexName: lsi})
	r.scan("LSI scan filtering without a fetch", dynamodb.ScanInput{IndexName: lsi, FilterExpression: exists})
	r.scan("LSI scan filtering what it fetches", dynamodb.ScanInput{
		IndexName: lsi, FilterExpression: exists, ProjectionExpression: aws.String("b"),
	})

	r.pages("GSI query", func(label string, start dynamoDBItem) dynamoDBItem {
		return r.query(label, onGSI(dynamodb.QueryInput{Limit: aws.Int32(1), ExclusiveStartKey: start}))
	})
	r.pages("GSI scan", func(label string, start dynamoDBItem) dynamoDBItem {
		return r.scan(label, dynamodb.ScanInput{IndexName: gsi, Limit: aws.Int32(2), ExclusiveStartKey: start})
	})
	r.pages("LSI query", func(label string, start dynamoDBItem) dynamoDBItem {
		return r.query(label, onLSI(dynamodb.QueryInput{Limit: aws.Int32(2), ExclusiveStartKey: start}))
	})

	golden.New(t).Assert(t.Name(), r.result)
}

// tableText writes what DescribeTable shows of the billing mode, the attribute
// definitions, the throughput and the global indexes of table.
func tableText(t *testing.T, client *dynamodb.Client, table string) string {
	t.Helper()

	out, err := client.DescribeTable(t.Context(), &dynamodb.DescribeTableInput{TableName: aws.String(table)})
	if err != nil {
		t.Fatal(err)
	}

	units := func(throughput *types.ProvisionedThroughputDescription) string {
		if throughput == nil {
			return "none"
		}

		return fmt.Sprintf("%d/%d", aws.ToInt64(throughput.ReadCapacityUnits), aws.ToInt64(throughput.WriteCapacityUnits))
	}

	// Every state these tests reach has a summary, so that a lost one shows.
	billing := types.BillingMode("none")
	if out.Table.BillingModeSummary != nil {
		billing = out.Table.BillingModeSummary.BillingMode
	}

	definitions := make([]string, 0, len(out.Table.AttributeDefinitions))
	for _, definition := range out.Table.AttributeDefinitions {
		definitions = append(definitions, aws.ToString(definition.AttributeName)+" "+string(definition.AttributeType))
	}

	slices.Sort(definitions)

	text := fmt.Sprintf("%s %s, defines %s", billing, units(out.Table.ProvisionedThroughput),
		strings.Join(definitions, ", "))

	for _, index := range out.Table.GlobalSecondaryIndexes {
		keys := make([]string, 0, len(index.KeySchema))
		for _, key := range index.KeySchema {
			keys = append(keys, aws.ToString(key.AttributeName))
		}

		text += fmt.Sprintf("; %s on %s, %s %v, %s, %s", aws.ToString(index.IndexName), strings.Join(keys, " "),
			index.Projection.ProjectionType, index.Projection.NonKeyAttributes, index.IndexStatus,
			units(index.ProvisionedThroughput))
	}

	return text
}

// TestDynamoDB_UpdateTableIndexes changes a global index with the requests the
// Terraform AWS provider sends: every attribute definition with a new index,
// and one index a request.
func TestDynamoDB_UpdateTableIndexes(t *testing.T) {
	client := newDynamoDBClient(t)
	table := createIndexTable(t, client, &dynamodb.CreateTableInput{
		KeySchema: dynamoDBKeySchema("pk"), AttributeDefinitions: dynamoDBStringDefinitions("pk"),
		BillingMode: types.BillingModePayPerRequest,
	})
	putDynamoDBItems(t, client, table,
		dynamoDBItem{"pk": dynamoDBString("in"), "gpk": dynamoDBString("g"), "a": dynamoDBString("a1")},
		dynamoDBItem{"pk": dynamoDBString("out")})

	r := &indexReader{t: t, client: client, table: table, result: map[string]string{}}
	five := &types.ProvisionedThroughput{ReadCapacityUnits: aws.Int64(5), WriteCapacityUnits: aws.Int64(5)}
	two := &types.ProvisionedThroughput{ReadCapacityUnits: aws.Int64(2), WriteCapacityUnits: aws.Int64(3)}
	create := types.GlobalSecondaryIndexUpdate{Create: &types.CreateGlobalSecondaryIndexAction{
		IndexName: aws.String("gsi"), KeySchema: dynamoDBKeySchema("gpk"),
		Projection: &types.Projection{ProjectionType: types.ProjectionTypeInclude, NonKeyAttributes: []string{"a"}},
	}}
	throughputOf := func(throughput *types.ProvisionedThroughput) []types.GlobalSecondaryIndexUpdate {
		return []types.GlobalSecondaryIndexUpdate{{Update: &types.UpdateGlobalSecondaryIndexAction{
			IndexName: aws.String("gsi"), ProvisionedThroughput: throughput,
		}}}
	}
	update := func(label string, input dynamodb.UpdateTableInput) {
		t.Helper()

		input.TableName = aws.String(table)

		_, err := client.UpdateTable(t.Context(), &input)
		// The name differs on every run, and a refusal can quote it.
		outcome := strings.ReplaceAll(dynamoDBOutcome(t, err), table, "TABLE")
		r.result[label] = outcome + ": " + tableText(t, client, table)
	}
	read := func(label string) {
		t.Helper()

		r.scan(label, dynamodb.ScanInput{IndexName: aws.String("gsi")})
	}
	adding := dynamodb.UpdateTableInput{
		AttributeDefinitions:        dynamoDBStringDefinitions("pk", "gpk"),
		GlobalSecondaryIndexUpdates: []types.GlobalSecondaryIndexUpdate{create},
	}
	removing := dynamodb.UpdateTableInput{
		GlobalSecondaryIndexUpdates: []types.GlobalSecondaryIndexUpdate{{
			Delete: &types.DeleteGlobalSecondaryIndexAction{IndexName: aws.String("gsi")},
		}},
	}

	update("01 add an index", adding)
	read("02 read it")
	update("03 add it again", adding)
	update("04 remove it", removing)
	read("05 read the removed index")
	update("06 remove it again", removing)
	update("07 add it back", adding)
	update("08 provisioned without an index throughput", dynamodb.UpdateTableInput{
		BillingMode: types.BillingModeProvisioned, ProvisionedThroughput: five,
	})
	update("09 provisioned", dynamodb.UpdateTableInput{
		BillingMode: types.BillingModeProvisioned, ProvisionedThroughput: five,
		GlobalSecondaryIndexUpdates: throughputOf(five),
	})
	update("10 a new index throughput", dynamodb.UpdateTableInput{GlobalSecondaryIndexUpdates: throughputOf(two)})
	update("11 a new table throughput", dynamodb.UpdateTableInput{ProvisionedThroughput: two})
	update("11 the same index throughput", dynamodb.UpdateTableInput{GlobalSecondaryIndexUpdates: throughputOf(two)})
	update("11 the same table throughput", dynamodb.UpdateTableInput{ProvisionedThroughput: two})
	update("12 on demand with a throughput", dynamodb.UpdateTableInput{
		BillingMode: types.BillingModePayPerRequest, ProvisionedThroughput: five,
	})
	update("13 on demand", dynamodb.UpdateTableInput{BillingMode: types.BillingModePayPerRequest})
	read("14 read it after the changes")

	golden.New(t).Assert(t.Name(), r.result)
}

// cancellationText writes the outcome of a transaction and, when it was
// cancelled, the reason of each action.
func cancellationText(t *testing.T, err error) string {
	t.Helper()

	text := dynamoDBOutcome(t, err)

	var cancelled *types.TransactionCanceledException
	if errors.As(err, &cancelled) {
		for _, reason := range cancelled.CancellationReasons {
			text += fmt.Sprintf(" | %s %s {%s}", aws.ToString(reason.Code), aws.ToString(reason.Message),
				itemText(reason.Item))
		}
	}

	return text
}

// TestDynamoDB_RefusedKeyTypes covers writes of a key of another type, and the
// transactions that are cancelled rather than refused.
func TestDynamoDB_RefusedKeyTypes(t *testing.T) {
	client := newDynamoDBClient(t)
	table := createIndexTable(t, client, &dynamodb.CreateTableInput{
		KeySchema: dynamoDBKeySchema("pk"), AttributeDefinitions: dynamoDBStringDefinitions("pk", "gk"),
		BillingMode: types.BillingModePayPerRequest,
		GlobalSecondaryIndexes: []types.GlobalSecondaryIndex{{
			IndexName: aws.String("gsi"), KeySchema: dynamoDBKeySchema("gk"),
			Projection: &types.Projection{ProjectionType: types.ProjectionTypeAll},
		}},
	})
	name := aws.String(table)
	key := dynamoDBItem{"pk": dynamoDBString("p")}
	putDynamoDBItems(t, client, table, dynamoDBItem{"pk": dynamoDBString("p"), "gk": dynamoDBString("x")})

	result := map[string]string{}
	number := dynamoDBNumber("5")
	list := &types.AttributeValueMemberL{Value: []types.AttributeValue{dynamoDBString("x")}}
	numberKey := dynamoDBItem{"pk": number}
	wrongItem := dynamoDBItem{"pk": dynamoDBString("new"), "gk": number}

	put := func(label string, item dynamoDBItem) {
		t.Helper()

		_, err := client.PutItem(t.Context(), &dynamodb.PutItemInput{TableName: name, Item: item})
		result[label] = dynamoDBOutcome(t, err)
	}
	put("PutItem of a number", wrongItem)
	put("PutItem of an empty string", dynamoDBItem{"pk": dynamoDBString("new"), "gk": dynamoDBString("")})

	_, err := client.BatchWriteItem(t.Context(), &dynamodb.BatchWriteItemInput{
		RequestItems: map[string][]types.WriteRequest{table: {{PutRequest: &types.PutRequest{
			Item: dynamoDBItem{"pk": dynamoDBString("new"), "gk": list},
		}}}},
	})
	result["BatchWriteItem of a list"] = dynamoDBOutcome(t, err)

	_, err = client.UpdateItem(t.Context(), &dynamodb.UpdateItemInput{
		TableName: name, Key: key, UpdateExpression: aws.String("SET gk = :v"),
		ExpressionAttributeValues: dynamoDBItem{":v": number},
	})
	result["UpdateItem to a number"] = dynamoDBOutcome(t, err)

	_, err = client.UpdateItem(t.Context(), &dynamodb.UpdateItemInput{
		TableName: name, Key: key, AttributeUpdates: map[string]types.AttributeValueUpdate{
			"gk": {Action: types.AttributeActionPut, Value: number},
		},
	})
	result["AttributeUpdates to a number"] = dynamoDBOutcome(t, err)

	put("PutItem of an empty table key", dynamoDBItem{"pk": dynamoDBString("")})

	for label, badKey := range map[string]dynamoDBItem{
		"of an empty key":             {"pk": dynamoDBString("")},
		"of a number key":             numberKey,
		"of a key and more than that": {"pk": dynamoDBString("p"), "gk": dynamoDBString("x")},
	} {
		_, err = client.GetItem(t.Context(), &dynamodb.GetItemInput{TableName: name, Key: badKey})
		result["GetItem "+label] = dynamoDBOutcome(t, err)

		_, err = client.TransactGetItems(t.Context(), &dynamodb.TransactGetItemsInput{
			TransactItems: []types.TransactGetItem{{Get: &types.Get{TableName: name, Key: badKey}}},
		})
		result["TransactGetItems "+label] = cancellationText(t, err)
	}

	write := func(label string, items ...types.TransactWriteItem) {
		t.Helper()

		_, err := client.TransactWriteItems(t.Context(), &dynamodb.TransactWriteItemsInput{TransactItems: items})
		result[label] = cancellationText(t, err)
	}
	write("transaction Put of a number index key",
		types.TransactWriteItem{Put: &types.Put{TableName: name, Item: wrongItem}})
	write("transaction Update to a number index key", types.TransactWriteItem{Update: &types.Update{
		TableName: name, Key: key, UpdateExpression: aws.String("SET gk = :v"),
		ExpressionAttributeValues: dynamoDBItem{":v": number},
	}})
	write("transaction Put of a number table key",
		types.TransactWriteItem{Put: &types.Put{TableName: name, Item: numberKey}})
	write("transaction Delete of a number table key",
		types.TransactWriteItem{Delete: &types.Delete{TableName: name, Key: numberKey}})
	write("transaction with a failed condition",
		types.TransactWriteItem{ConditionCheck: &types.ConditionCheck{
			TableName: name, Key: key, ConditionExpression: aws.String("attribute_not_exists(pk)"),
			ReturnValuesOnConditionCheckFailure: types.ReturnValuesOnConditionCheckFailureAllOld,
		}},
		types.TransactWriteItem{Put: &types.Put{TableName: name, Item: dynamoDBItem{"pk": dynamoDBString("q")}}})

	_, err = client.TransactGetItems(t.Context(), &dynamodb.TransactGetItemsInput{
		TransactItems: []types.TransactGetItem{
			{Get: &types.Get{TableName: name, Key: key}},
			{Get: &types.Get{TableName: name, Key: dynamoDBItem{}}},
		},
	})
	result["TransactGetItems with an empty key"] = cancellationText(t, err)

	r := &indexReader{t: t, client: client, table: table, result: result}
	r.scan("the table after the refusals", dynamodb.ScanInput{})

	golden.New(t).Assert(t.Name(), result)
}
