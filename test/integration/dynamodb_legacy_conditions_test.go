//go:build integration

package integration

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/sivchari/golden"
)

// newLegacyItems creates a table holding the items (p, a), (p, b) and (p, c);
// c has none of the other attributes.
func newLegacyItems(t *testing.T) (*dynamodb.Client, string) {
	t.Helper()

	client, table := newExpressionTable(t, types.ScalarAttributeTypeS)

	for _, item := range []map[string]types.AttributeValue{
		{
			"sk": dynamoDBString("a"), "s": dynamoDBString("apple"), "n": dynamoDBNumber("5"),
			"ss": dynamoDBStringSet("x", "y"), "b": dynamoDBBinary(1, 2, 3),
		},
		{"sk": dynamoDBString("b"), "s": dynamoDBString("banana"), "n": dynamoDBNumber("7")},
		{"sk": dynamoDBString("c")},
	} {
		item["pk"] = dynamoDBString("p")

		_, err := client.PutItem(context.Background(), &dynamodb.PutItemInput{TableName: aws.String(table), Item: item})
		if err != nil {
			t.Fatal(err)
		}
	}

	return client, table
}

func legacyKey(sortKey string) map[string]types.AttributeValue {
	return map[string]types.AttributeValue{"pk": dynamoDBString("p"), "sk": dynamoDBString(sortKey)}
}

func expectValue(value types.AttributeValue) types.ExpectedAttributeValue {
	return types.ExpectedAttributeValue{Value: value}
}

func expect(operator types.ComparisonOperator, values ...types.AttributeValue) types.ExpectedAttributeValue {
	return types.ExpectedAttributeValue{ComparisonOperator: operator, AttributeValueList: values}
}

func expectedCases() map[string]map[string]types.ExpectedAttributeValue {
	apple, five := dynamoDBString("apple"), dynamoDBNumber("5")
	one := func(name string, value types.ExpectedAttributeValue) map[string]types.ExpectedAttributeValue {
		return map[string]types.ExpectedAttributeValue{name: value}
	}

	return map[string]map[string]types.ExpectedAttributeValue{
		"value matches":                  one("s", expectValue(apple)),
		"value differs":                  one("s", expectValue(dynamoDBString("pear"))),
		"exists with value":              one("s", types.ExpectedAttributeValue{Exists: aws.Bool(true), Value: apple}),
		"must not exist, exists":         one("s", types.ExpectedAttributeValue{Exists: aws.Bool(false)}),
		"must not exist, absent":         one("zz", types.ExpectedAttributeValue{Exists: aws.Bool(false)}),
		"EQ true":                        one("n", expect("EQ", five)),
		"EQ another type":                one("n", expect("EQ", dynamoDBString("5"))),
		"operator with Value":            one("n", types.ExpectedAttributeValue{ComparisonOperator: "GE", Value: five}),
		"NE false":                       one("n", expect("NE", five)),
		"LT false":                       one("n", expect("LT", five)),
		"LE true":                        one("n", expect("LE", five)),
		"GT false":                       one("n", expect("GT", five)),
		"BETWEEN true":                   one("n", expect("BETWEEN", dynamoDBNumber("1"), five)),
		"IN true":                        one("s", expect("IN", dynamoDBString("fig"), apple)),
		"IN false":                       one("s", expect("IN", dynamoDBString("fig"))),
		"BEGINS_WITH true":               one("s", expect("BEGINS_WITH", dynamoDBString("app"))),
		"BEGINS_WITH binary true":        one("b", expect("BEGINS_WITH", dynamoDBBinary(1))),
		"CONTAINS substring":             one("s", expect("CONTAINS", dynamoDBString("ppl"))),
		"CONTAINS set member":            one("ss", expect("CONTAINS", dynamoDBString("y"))),
		"CONTAINS bytes":                 one("b", expect("CONTAINS", dynamoDBBinary(2, 3))),
		"NOT_CONTAINS true":              one("s", expect("NOT_CONTAINS", dynamoDBString("fig"))),
		"NOT_CONTAINS of an absent name": one("zz", expect("NOT_CONTAINS", apple)),
		"NE of an absent name":           one("zz", expect("NE", apple)),
		"NULL false":                     one("s", expect("NULL")),
		"NOT_NULL true":                  one("s", expect("NOT_NULL")),
		"both of two":                    {"s": expectValue(apple), "n": expectValue(dynamoDBNumber("6"))},
		"Exists with an operator":        one("s", types.ExpectedAttributeValue{Exists: aws.Bool(true), ComparisonOperator: "EQ", Value: apple}),
		"Value and a list":               one("s", types.ExpectedAttributeValue{Value: apple, AttributeValueList: []types.AttributeValue{apple}}),
		"list without an operator":       one("s", types.ExpectedAttributeValue{AttributeValueList: []types.AttributeValue{apple}}),
		"must not exist with a value":    one("s", types.ExpectedAttributeValue{Exists: aws.Bool(false), Value: apple}),
		"exists without a value":         one("s", types.ExpectedAttributeValue{Exists: aws.Bool(true)}),
		"empty entry":                    one("s", types.ExpectedAttributeValue{}),
		"EQ without a value":             one("s", expect("EQ")),
		"BETWEEN with one value":         one("n", expect("BETWEEN", five)),
		"LT a boolean":                   one("n", expect("LT", &types.AttributeValueMemberBOOL{Value: true})),
		"IN of two types":                one("n", expect("IN", five, apple)),
	}
}

func TestDynamoDB_LegacyExpected(t *testing.T) {
	client, table := newLegacyItems(t)
	result := map[string]string{}

	// An UpdateItem without updates changes nothing, so each case sees the
	// same item.
	for label, expected := range expectedCases() {
		_, err := client.UpdateItem(t.Context(), &dynamodb.UpdateItemInput{
			TableName: aws.String(table), Key: legacyKey("a"), Expected: expected,
		})
		result[label] = dynamoDBOutcome(t, err)
	}

	either := map[string]types.ExpectedAttributeValue{
		"s": expectValue(dynamoDBString("apple")), "n": expectValue(dynamoDBNumber("6")),
	}
	update := func(label string, input *dynamodb.UpdateItemInput) {
		input.TableName, input.Key = aws.String(table), legacyKey("a")
		_, err := client.UpdateItem(t.Context(), input)
		result[label] = dynamoDBOutcome(t, err)
	}

	update("either of two", &dynamodb.UpdateItemInput{Expected: either, ConditionalOperator: "OR"})
	update("OR of one", &dynamodb.UpdateItemInput{
		Expected:            map[string]types.ExpectedAttributeValue{"s": either["s"]},
		ConditionalOperator: "OR",
	})
	update("unknown ConditionalOperator", &dynamodb.UpdateItemInput{Expected: either, ConditionalOperator: "XOR"})
	update("Expected and ConditionExpression", &dynamodb.UpdateItemInput{
		Expected: either, ConditionExpression: aws.String("attribute_exists(s)"),
	})
	update("Expected and values", &dynamodb.UpdateItemInput{
		Expected: either, ExpressionAttributeValues: map[string]types.AttributeValue{":v": dynamoDBString("v")},
	})
	update("AttributeUpdates and UpdateExpression", &dynamodb.UpdateItemInput{
		AttributeUpdates: map[string]types.AttributeValueUpdate{"z": {Value: dynamoDBString("v")}},
		UpdateExpression: aws.String("REMOVE y"),
	})

	absent := map[string]types.ExpectedAttributeValue{"pk": {Exists: aws.Bool(false)}}

	_, err := client.PutItem(t.Context(), &dynamodb.PutItemInput{
		TableName: aws.String(table), Item: legacyKey("a"), Expected: absent,
	})
	result["put over an existing item"] = dynamoDBOutcome(t, err)

	_, err = client.DeleteItem(t.Context(), &dynamodb.DeleteItemInput{
		TableName: aws.String(table), Key: legacyKey("a"), Expected: absent,
	})
	result["delete of an item expected absent"] = dynamoDBOutcome(t, err)

	stored, err := client.GetItem(t.Context(), &dynamodb.GetItemInput{TableName: aws.String(table), Key: legacyKey("a")})
	if err != nil {
		t.Fatal(err)
	}

	result["item afterwards"] = itemText(stored.Item)

	// Writes whose Expected holds.
	added := legacyKey("d")

	_, err = client.PutItem(t.Context(), &dynamodb.PutItemInput{
		TableName: aws.String(table), Item: added, Expected: absent,
	})
	result["put of a new item"] = dynamoDBOutcome(t, err)

	updated, err := client.UpdateItem(t.Context(), &dynamodb.UpdateItemInput{
		TableName: aws.String(table), Key: added, ReturnValues: types.ReturnValueAllNew,
		AttributeUpdates: map[string]types.AttributeValueUpdate{"s": {Value: dynamoDBString("date")}},
		Expected:         map[string]types.ExpectedAttributeValue{"s": {Exists: aws.Bool(false)}},
	})
	result["update with AttributeUpdates and Expected"] = dynamoDBOutcome(t, err)

	if err == nil {
		result["updated item"] = itemText(updated.Attributes)
	}

	_, err = client.DeleteItem(t.Context(), &dynamodb.DeleteItemInput{
		TableName: aws.String(table), Key: added,
		Expected: map[string]types.ExpectedAttributeValue{"s": expectValue(dynamoDBString("date"))},
	})
	result["delete of the item expected"] = dynamoDBOutcome(t, err)

	golden.New(t).Assert(t.Name(), result)
}

func TestDynamoDB_LegacyFilters(t *testing.T) {
	client, table := newLegacyItems(t)
	result := map[string]string{}
	partition := map[string]types.Condition{"pk": legacyCondition("EQ", dynamoDBString("p"))}
	overFive := legacyCondition("GT", dynamoDBNumber("5"))
	startsWithA := legacyCondition("BEGINS_WITH", dynamoDBString("a"))

	query := func(label string, input *dynamodb.QueryInput) {
		input.TableName = aws.String(table)

		out, err := client.Query(t.Context(), input)
		if err != nil {
			result[label] = dynamoDBOutcome(t, err)

			return
		}

		result[label] = sortKeysText(out.Items)
	}
	scan := func(label string, input *dynamodb.ScanInput) {
		input.TableName = aws.String(table)

		out, err := client.Scan(t.Context(), input)
		if err != nil {
			result[label] = dynamoDBOutcome(t, err)

			return
		}

		slicesByKey(out.Items)
		result[label] = sortKeysText(out.Items)
	}

	either := map[string]types.Condition{"n": overFive, "s": startsWithA}
	query("QueryFilter", &dynamodb.QueryInput{KeyConditions: partition, QueryFilter: map[string]types.Condition{"n": overFive}})
	query("QueryFilter of both", &dynamodb.QueryInput{KeyConditions: partition, QueryFilter: either})
	query("QueryFilter of either", &dynamodb.QueryInput{KeyConditions: partition, QueryFilter: either, ConditionalOperator: "OR"})
	query("QueryFilter on the sort key", &dynamodb.QueryInput{
		KeyConditions: partition, QueryFilter: map[string]types.Condition{"sk": startsWithA},
	})
	query("QueryFilter and KeyConditionExpression", &dynamodb.QueryInput{
		KeyConditionExpression:    aws.String("pk = :p"),
		ExpressionAttributeValues: map[string]types.AttributeValue{":p": dynamoDBString("p")},
		QueryFilter:               map[string]types.Condition{"n": overFive},
	})
	query("KeyConditions and FilterExpression", &dynamodb.QueryInput{
		KeyConditions: partition, FilterExpression: aws.String("attribute_exists(s)"),
	})

	scan("ScanFilter", &dynamodb.ScanInput{ScanFilter: map[string]types.Condition{"s": startsWithA}})
	scan("ScanFilter NOT_CONTAINS", &dynamodb.ScanInput{
		ScanFilter: map[string]types.Condition{"s": legacyCondition("NOT_CONTAINS", dynamoDBString("pp"))},
	})
	scan("ScanFilter CONTAINS bytes", &dynamodb.ScanInput{
		ScanFilter: map[string]types.Condition{"b": legacyCondition("CONTAINS", dynamoDBBinary(2))},
	})
	scan("ScanFilter of either", &dynamodb.ScanInput{ScanFilter: either, ConditionalOperator: "OR"})
	scan("ScanFilter unknown operator", &dynamodb.ScanInput{
		ScanFilter: map[string]types.Condition{"s": legacyCondition("BOGUS", dynamoDBString("a"))},
	})
	scan("ScanFilter and FilterExpression", &dynamodb.ScanInput{
		ScanFilter: either, FilterExpression: aws.String("attribute_exists(s)"),
	})

	golden.New(t).Assert(t.Name(), result)
}

func TestDynamoDB_AttributesToGet(t *testing.T) {
	client, table := newLegacyItems(t)
	result := map[string]string{}
	attributes := []string{"sk", "s", "zz"}

	got, err := client.GetItem(t.Context(), &dynamodb.GetItemInput{
		TableName: aws.String(table), Key: legacyKey("a"), AttributesToGet: attributes,
	})
	if err != nil {
		t.Fatal(err)
	}

	result["GetItem"] = itemText(got.Item)

	batch, err := client.BatchGetItem(t.Context(), &dynamodb.BatchGetItemInput{
		RequestItems: map[string]types.KeysAndAttributes{
			table: {Keys: []map[string]types.AttributeValue{legacyKey("b")}, AttributesToGet: attributes},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	for _, item := range batch.Responses[table] {
		result["BatchGetItem"] = itemText(item)
	}

	scanned, err := client.Scan(t.Context(), &dynamodb.ScanInput{
		TableName: aws.String(table), AttributesToGet: []string{"n"},
	})
	if err != nil {
		t.Fatal(err)
	}

	for _, item := range scanned.Items {
		result["Scan "+itemText(item)] = "returned"
	}

	_, err = client.GetItem(t.Context(), &dynamodb.GetItemInput{
		TableName: aws.String(table), Key: legacyKey("a"), AttributesToGet: attributes,
		ProjectionExpression: aws.String("s"),
	})
	result["AttributesToGet and ProjectionExpression"] = dynamoDBOutcome(t, err)

	golden.New(t).Assert(t.Name(), result)
}

// slicesByKey orders scanned items by sort key, which a Scan does not promise.
func slicesByKey(items []map[string]types.AttributeValue) {
	slices.SortFunc(items, func(a, b map[string]types.AttributeValue) int {
		return strings.Compare(attributeText(a["sk"]), attributeText(b["sk"]))
	})
}
