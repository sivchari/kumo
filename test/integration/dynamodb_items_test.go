//go:build integration

package integration

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/sivchari/golden"
)

// largeValue is a value that makes an item of just under the 400 KB limit.
func largeValue() types.AttributeValue {
	return dynamoDBString(strings.Repeat("x", 390<<10))
}

// cancellationReasonsOf returns the reasons of a cancelled transaction, or the
// error itself when it is another one.
func cancellationReasonsOf(t *testing.T, err error) []string {
	t.Helper()

	var cancelled *types.TransactionCanceledException
	if !errors.As(err, &cancelled) {
		t.Fatalf("got %v, want a cancelled transaction", err)
	}

	reasons := make([]string, 0, len(cancelled.CancellationReasons))
	for _, reason := range cancelled.CancellationReasons {
		reasons = append(reasons, aws.ToString(reason.Code)+": "+aws.ToString(reason.Message))
	}

	return reasons
}

func TestDynamoDB_UpdatedReturnValues(t *testing.T) {
	client := newDynamoDBClient(t)
	table := createSettingsTable(t, client, "test-items-updated")

	update := func(key string, returnValues types.ReturnValue, expression string) dynamoDBItem {
		t.Helper()

		input := &dynamodb.UpdateItemInput{
			TableName:        aws.String(table),
			Key:              dynamoDBItem{"pk": dynamoDBString(key)},
			UpdateExpression: aws.String(expression),
			ReturnValues:     returnValues,
		}
		if strings.HasPrefix(expression, "SET") {
			input.ExpressionAttributeValues = dynamoDBItem{":v": dynamoDBString("new")}
		}

		out, err := client.UpdateItem(t.Context(), input)
		if err != nil {
			t.Fatal(err)
		}

		return out.Attributes
	}

	for _, key := range []string{"new", "old"} {
		putDynamoDBItems(t, client, table, dynamoDBItem{
			"pk":    dynamoDBString(key),
			"keep":  dynamoDBString("kept"),
			"value": dynamoDBString("old"),
			"map": &types.AttributeValueMemberM{Value: dynamoDBItem{
				"set": dynamoDBString("old"), "removed": dynamoDBString("old"), "kept": dynamoDBString("kept"),
			}},
			"list": dynamoDBList(dynamoDBString("old"), dynamoDBString("kept")),
		})
	}

	// list[9] is past the end, so it appends.
	const expression = "SET #v = :v, added = :v, map.#s = :v, list[0] = :v, list[9] = :v REMOVE map.removed"

	golden.New(t).Assert(t.Name(), map[string]dynamoDBItem{
		"updatedNew": updateWithNames(t, client, table, "new", types.ReturnValueUpdatedNew, expression),
		"updatedOld": updateWithNames(t, client, table, "old", types.ReturnValueUpdatedOld, expression),
		// Nothing that was removed is new.
		"removedNew": update("new", types.ReturnValueUpdatedNew, "REMOVE keep"),
		// An item that the update creates has nothing old.
		"createdOld": update("created", types.ReturnValueUpdatedOld, "SET added = :v"),
	})
}

// updateWithNames runs the expression, whose #v and #s name "value" and "set",
// and returns the attributes of the answer.
func updateWithNames(
	t *testing.T, client *dynamodb.Client, table, key string, returnValues types.ReturnValue, expression string,
) dynamoDBItem {
	t.Helper()

	out, err := client.UpdateItem(t.Context(), &dynamodb.UpdateItemInput{
		TableName:                 aws.String(table),
		Key:                       dynamoDBItem{"pk": dynamoDBString(key)},
		UpdateExpression:          aws.String(expression),
		ExpressionAttributeNames:  map[string]string{"#v": "value", "#s": "set"},
		ExpressionAttributeValues: dynamoDBItem{":v": dynamoDBString("new")},
		ReturnValues:              returnValues,
	})
	if err != nil {
		t.Fatal(err)
	}

	return out.Attributes
}

func TestDynamoDB_ReturnValuesRefused(t *testing.T) {
	client := newDynamoDBClient(t)
	ctx := t.Context()
	table := aws.String(createSettingsTable(t, client, "test-items-returnvalues"))
	item := dynamoDBItem{"pk": dynamoDBString("a")}

	_, put := client.PutItem(ctx, &dynamodb.PutItemInput{TableName: table, Item: item, ReturnValues: types.ReturnValueAllNew})
	_, deleted := client.DeleteItem(ctx, &dynamodb.DeleteItemInput{
		TableName: table, Key: item, ReturnValues: types.ReturnValueUpdatedOld,
	})
	_, updated := client.UpdateItem(ctx, &dynamodb.UpdateItemInput{TableName: table, Key: item, ReturnValues: "EVERYTHING"})

	golden.New(t).Assert(t.Name(), map[string]map[string]string{
		"put":    apiErrorOf(t, put),
		"delete": apiErrorOf(t, deleted),
		"update": apiErrorOf(t, updated),
	})
}

func TestDynamoDB_ItemSizeLimit(t *testing.T) {
	client := newDynamoDBClient(t)
	ctx := t.Context()
	table := createSettingsTable(t, client, "test-items-size")
	key := dynamoDBItem{"pk": dynamoDBString("a")}
	tooLarge := dynamoDBItem{"pk": dynamoDBString("b"), "v": dynamoDBString(strings.Repeat("x", 400<<10))}
	grow := &types.Update{
		TableName:                 aws.String(table),
		Key:                       key,
		UpdateExpression:          aws.String("SET w = :w"),
		ExpressionAttributeValues: dynamoDBItem{":w": dynamoDBString(strings.Repeat("x", 20<<10))},
	}

	putDynamoDBItems(t, client, table, dynamoDBItem{"pk": dynamoDBString("a"), "v": largeValue()})

	_, put := client.PutItem(ctx, &dynamodb.PutItemInput{TableName: aws.String(table), Item: tooLarge})
	_, update := client.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName: grow.TableName, Key: grow.Key,
		UpdateExpression: grow.UpdateExpression, ExpressionAttributeValues: grow.ExpressionAttributeValues,
	})
	_, batch := client.BatchWriteItem(ctx, &dynamodb.BatchWriteItemInput{
		RequestItems: map[string][]types.WriteRequest{table: {{PutRequest: &types.PutRequest{Item: tooLarge}}}},
	})
	_, transactPut := client.TransactWriteItems(ctx, &dynamodb.TransactWriteItemsInput{
		TransactItems: []types.TransactWriteItem{{Put: &types.Put{TableName: aws.String(table), Item: tooLarge}}},
	})
	_, transactUpdate := client.TransactWriteItems(ctx, &dynamodb.TransactWriteItemsInput{
		TransactItems: []types.TransactWriteItem{{Update: grow}},
	})

	stored, err := client.Scan(ctx, &dynamodb.ScanInput{TableName: aws.String(table), ProjectionExpression: aws.String("pk, w")})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name(), map[string]any{
		"put":            apiErrorOf(t, put),
		"update":         apiErrorOf(t, update),
		"batchWrite":     apiErrorOf(t, batch),
		"transactPut":    apiErrorOf(t, transactPut),
		"transactUpdate": cancellationReasonsOf(t, transactUpdate),
		"stored":         stored.Items,
	})
}

// pageSummary is the size of a page and where it ended.
type pageSummary struct {
	Count, ScannedCount int
	LastSortKey         string
}

func summarizePage(count, scanned int32, lastKey dynamoDBItem) pageSummary {
	page := pageSummary{Count: int(count), ScannedCount: int(scanned)}
	if last, ok := lastKey["sk"].(*types.AttributeValueMemberS); ok {
		page.LastSortKey = last.Value
	}

	return page
}

func TestDynamoDB_PageSizeLimit(t *testing.T) {
	client := newDynamoDBClient(t)
	ctx := t.Context()
	table := aws.String(createIndexTable(t, client, &dynamodb.CreateTableInput{
		KeySchema:            dynamoDBKeySchema("pk", "sk"),
		AttributeDefinitions: dynamoDBStringDefinitions("pk", "sk"),
		BillingMode:          types.BillingModePayPerRequest,
		GlobalSecondaryIndexes: []types.GlobalSecondaryIndex{{
			IndexName:  aws.String("keys"),
			KeySchema:  dynamoDBKeySchema("pk"),
			Projection: &types.Projection{ProjectionType: types.ProjectionTypeKeysOnly},
		}},
	}))

	for _, sk := range []string{"1", "2", "3", "4"} {
		putDynamoDBItems(t, client, *table, dynamoDBItem{
			"pk": dynamoDBString("p"), "sk": dynamoDBString(sk), "v": largeValue(),
		})
	}

	query := func(index, filter *string, start dynamoDBItem) (pageSummary, dynamoDBItem) {
		t.Helper()

		values := dynamoDBItem{":p": dynamoDBString("p")}
		if filter != nil {
			values[":no"] = dynamoDBString("no")
		}

		out, err := client.Query(ctx, &dynamodb.QueryInput{
			TableName: table, IndexName: index, KeyConditionExpression: aws.String("pk = :p"),
			FilterExpression: filter, ExpressionAttributeValues: values, ExclusiveStartKey: start,
		})
		if err != nil {
			t.Fatal(err)
		}

		return summarizePage(out.Count, out.ScannedCount, out.LastEvaluatedKey), out.LastEvaluatedKey
	}

	scan := func(start dynamoDBItem) (pageSummary, dynamoDBItem) {
		t.Helper()

		out, err := client.Scan(ctx, &dynamodb.ScanInput{TableName: table, ExclusiveStartKey: start})
		if err != nil {
			t.Fatal(err)
		}

		return summarizePage(out.Count, out.ScannedCount, out.LastEvaluatedKey), out.LastEvaluatedKey
	}

	first, next := query(nil, nil, nil)
	second, _ := query(nil, nil, next)
	// The limit is on what is read, so it also ends a page that returns nothing.
	filtered, _ := query(nil, aws.String("v = :no"), nil)
	// An index that holds only the keys reads little of each item.
	keysOnly, _ := query(aws.String("keys"), nil, nil)
	scanFirst, scanNext := scan(nil)
	scanSecond, _ := scan(scanNext)

	golden.New(t).Assert(t.Name(), map[string]pageSummary{
		"query1":   first,
		"query2":   second,
		"filtered": filtered,
		"keysOnly": keysOnly,
		"scan1":    scanFirst,
		"scan2":    scanSecond,
	})
}

func TestDynamoDB_BatchGetSizeLimit(t *testing.T) {
	client := newDynamoDBClient(t)
	ctx := t.Context()
	table := createSettingsTable(t, client, "test-items-batchget")
	value := largeValue()

	// 45 items of 390 KB are more than 16 MB.
	keys := make([]dynamoDBItem, 0, 45)

	for i := range cap(keys) {
		key := dynamoDBString(fmt.Sprintf("%02d", i))
		putDynamoDBItems(t, client, table, dynamoDBItem{"pk": key, "v": value})

		keys = append(keys, dynamoDBItem{"pk": key})
	}

	get := func(request map[string]types.KeysAndAttributes) *dynamodb.BatchGetItemOutput {
		t.Helper()

		out, err := client.BatchGetItem(ctx, &dynamodb.BatchGetItemInput{RequestItems: request})
		if err != nil {
			t.Fatal(err)
		}

		return out
	}

	first := get(map[string]types.KeysAndAttributes{table: {Keys: keys}})
	if len(first.UnprocessedKeys) == 0 {
		t.Fatalf("got %d items and no unprocessed keys", len(first.Responses[table]))
	}

	rest := get(first.UnprocessedKeys)

	golden.New(t).Assert(t.Name(), map[string]int{
		"returned":    len(first.Responses[table]),
		"unprocessed": len(first.UnprocessedKeys[table].Keys),
		"thenFetched": len(rest.Responses[table]),
		"thenLeft":    len(rest.UnprocessedKeys),
	})
}

func TestDynamoDB_ClientRequestToken(t *testing.T) {
	client := newDynamoDBClient(t)
	ctx := t.Context()
	table := aws.String(createSettingsTable(t, client, "test-items-token"))
	counter := dynamoDBItem{"pk": dynamoDBString("counter")}
	gate := dynamoDBItem{"pk": dynamoDBString("gate")}

	add := func(token string, amount string, extra ...types.TransactWriteItem) error {
		_, err := client.TransactWriteItems(ctx, &dynamodb.TransactWriteItemsInput{
			ClientRequestToken: aws.String(token),
			TransactItems: append(extra, types.TransactWriteItem{Update: &types.Update{
				TableName:                 table,
				Key:                       counter,
				UpdateExpression:          aws.String("ADD n :n"),
				ExpressionAttributeValues: dynamoDBItem{":n": dynamoDBNumber(amount)},
			}}),
		})

		return err
	}

	stored := func() dynamoDBItem {
		t.Helper()

		out, err := client.GetItem(ctx, &dynamodb.GetItemInput{TableName: table, Key: counter})
		if err != nil {
			t.Fatal(err)
		}

		return out.Item
	}

	token := uniqueName("t")
	if err := add(token, "1"); err != nil {
		t.Fatal(err)
	}

	if err := add(token, "1"); err != nil {
		t.Fatal(err)
	}

	mismatch := add(token, "2")
	long := add(strings.Repeat("t", 37), "1")

	// A transaction that failed does not use up its token.
	gated := uniqueName("t")
	check := types.TransactWriteItem{ConditionCheck: &types.ConditionCheck{
		TableName: table, Key: gate, ConditionExpression: aws.String("attribute_exists(pk)"),
	}}
	refused := add(gated, "10", check)

	putDynamoDBItems(t, client, *table, gate)

	if err := add(gated, "10", check); err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name(), map[string]any{
		"mismatch": apiErrorOf(t, mismatch),
		"long":     apiErrorOf(t, long)["Code"],
		"refused":  cancellationReasonsOf(t, refused),
		"counter":  stored(),
	})
}

func TestDynamoDB_LimitRefused(t *testing.T) {
	client := newDynamoDBClient(t)
	ctx := t.Context()
	table := aws.String(createSettingsTable(t, client, "test-items-limit"))

	_, query := client.Query(ctx, &dynamodb.QueryInput{
		TableName: table, Limit: aws.Int32(0), KeyConditionExpression: aws.String("pk = :p"),
		ExpressionAttributeValues: dynamoDBItem{":p": dynamoDBString("p")},
	})
	_, scan := client.Scan(ctx, &dynamodb.ScanInput{TableName: table, Limit: aws.Int32(-1)})
	_, list := client.ListTables(ctx, &dynamodb.ListTablesInput{Limit: aws.Int32(0)})
	_, listOver := client.ListTables(ctx, &dynamodb.ListTablesInput{Limit: aws.Int32(101)})

	golden.New(t).Assert(t.Name(), map[string]map[string]string{
		"query":          apiErrorOf(t, query),
		"scan":           apiErrorOf(t, scan),
		"listTables":     apiErrorOf(t, list),
		"listTablesOver": apiErrorOf(t, listOver),
	})
}
