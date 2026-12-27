//go:build integration

package integration

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/sivchari/golden"
)

// newIndexedTable creates a table holding two items of partition "p", with a
// global index on gpk of each projection type and a KEYS_ONLY local index on
// lsk.
func newIndexedTable(t *testing.T) (*dynamodb.Client, string) {
	t.Helper()

	client := newDynamoDBClient(t)
	table := uniqueName("test-select")
	schema := func(names ...string) []types.KeySchemaElement {
		keys := []types.KeySchemaElement{{AttributeName: aws.String(names[0]), KeyType: types.KeyTypeHash}}
		if len(names) > 1 {
			keys = append(keys, types.KeySchemaElement{AttributeName: aws.String(names[1]), KeyType: types.KeyTypeRange})
		}

		return keys
	}
	global := func(name string, projection types.ProjectionType, nonKey ...string) types.GlobalSecondaryIndex {
		return types.GlobalSecondaryIndex{
			IndexName: aws.String(name), KeySchema: schema("gpk"),
			Projection: &types.Projection{ProjectionType: projection, NonKeyAttributes: nonKey},
		}
	}

	definitions := make([]types.AttributeDefinition, 0, 4)
	for _, name := range []string{"pk", "sk", "gpk", "lsk"} {
		definitions = append(definitions, types.AttributeDefinition{
			AttributeName: aws.String(name), AttributeType: types.ScalarAttributeTypeS,
		})
	}

	_, err := client.CreateTable(t.Context(), &dynamodb.CreateTableInput{
		TableName: aws.String(table), KeySchema: schema("pk", "sk"), AttributeDefinitions: definitions,
		BillingMode: types.BillingModePayPerRequest,
		GlobalSecondaryIndexes: []types.GlobalSecondaryIndex{
			global("keys", types.ProjectionTypeKeysOnly),
			global("include", types.ProjectionTypeInclude, "a"),
			global("all", types.ProjectionTypeAll),
		},
		LocalSecondaryIndexes: []types.LocalSecondaryIndex{{
			IndexName: aws.String("local"), KeySchema: schema("pk", "lsk"),
			Projection: &types.Projection{ProjectionType: types.ProjectionTypeKeysOnly},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteTable(context.Background(), &dynamodb.DeleteTableInput{TableName: aws.String(table)})
	})

	for _, sortKey := range []string{"1", "2"} {
		_, err := client.PutItem(t.Context(), &dynamodb.PutItemInput{
			TableName: aws.String(table),
			Item: map[string]types.AttributeValue{
				"pk": dynamoDBString("p"), "sk": dynamoDBString(sortKey), "gpk": dynamoDBString("g"),
				"lsk": dynamoDBString(sortKey), "a": dynamoDBString("a" + sortKey), "b": dynamoDBString("b" + sortKey),
			},
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	return client, table
}

// readText writes what a Query or Scan answered.
func readText(count, scanned int32, items []map[string]types.AttributeValue) string {
	text := fmt.Sprintf("count %d of %d", count, scanned)
	if items == nil {
		return text + ", no Items"
	}

	texts := make([]string, 0, len(items))
	for _, item := range items {
		texts = append(texts, "{"+itemText(item)+"}")
	}

	slices.Sort(texts)

	return text + " " + strings.Join(texts, " ")
}

func TestDynamoDB_Select(t *testing.T) {
	client, table := newIndexedTable(t)
	result := map[string]string{}

	query := func(label string, input *dynamodb.QueryInput) {
		input.TableName = aws.String(table)
		key, value := "pk", "p"

		if index := aws.ToString(input.IndexName); index != "" && index != "local" {
			key, value = "gpk", "g"
		}

		// The legacy KeyConditions cannot go with a ProjectionExpression.
		if input.ProjectionExpression == nil {
			input.KeyConditions = map[string]types.Condition{key: legacyCondition("EQ", dynamoDBString(value))}
		} else {
			input.KeyConditionExpression = aws.String(key + " = :key")
			input.ExpressionAttributeValues = map[string]types.AttributeValue{":key": dynamoDBString(value)}
		}

		out, err := client.Query(t.Context(), input)
		if err != nil {
			result[label] = dynamoDBOutcome(t, err)

			return
		}

		result[label] = readText(out.Count, out.ScannedCount, out.Items)
	}
	scan := func(label string, input *dynamodb.ScanInput) {
		input.TableName = aws.String(table)

		out, err := client.Scan(t.Context(), input)
		if err != nil {
			result[label] = dynamoDBOutcome(t, err)

			return
		}

		result[label] = readText(out.Count, out.ScannedCount, out.Items)
	}
	index := aws.String
	onlyFirst := map[string]types.Condition{"a": legacyCondition("EQ", dynamoDBString("a1"))}
	none := map[string]types.Condition{"a": legacyCondition("EQ", dynamoDBString("zz"))}

	query("COUNT", &dynamodb.QueryInput{Select: types.SelectCount})
	query("COUNT with a QueryFilter", &dynamodb.QueryInput{Select: types.SelectCount, QueryFilter: onlyFirst})
	query("nothing found", &dynamodb.QueryInput{QueryFilter: none})
	scan("Scan COUNT", &dynamodb.ScanInput{Select: types.SelectCount})
	scan("Scan nothing found", &dynamodb.ScanInput{ScanFilter: none})

	for _, selected := range []types.Select{types.SelectCount, types.SelectAllAttributes, types.SelectAllProjectedAttributes} {
		scan(string(selected)+" with a ProjectionExpression", &dynamodb.ScanInput{
			Select: selected, ProjectionExpression: aws.String("a"),
		})
	}

	scan("COUNT with AttributesToGet", &dynamodb.ScanInput{Select: types.SelectCount, AttributesToGet: []string{"a"}})
	query("SPECIFIC_ATTRIBUTES alone", &dynamodb.QueryInput{Select: types.SelectSpecificAttributes})
	query("SPECIFIC_ATTRIBUTES with AttributesToGet", &dynamodb.QueryInput{
		Select: types.SelectSpecificAttributes, AttributesToGet: []string{"a"},
	})
	scan("SPECIFIC_ATTRIBUTES with a ProjectionExpression", &dynamodb.ScanInput{
		Select: types.SelectSpecificAttributes, ProjectionExpression: aws.String("b"),
	})
	query("ALL_PROJECTED_ATTRIBUTES without an index", &dynamodb.QueryInput{Select: types.SelectAllProjectedAttributes})
	scan("Scan ALL_PROJECTED_ATTRIBUTES without an index", &dynamodb.ScanInput{Select: types.SelectAllProjectedAttributes})
	query("unknown Select", &dynamodb.QueryInput{Select: "EVERYTHING"})

	for _, name := range []string{"keys", "include", "all", "local"} {
		query(name+" ALL_PROJECTED_ATTRIBUTES", &dynamodb.QueryInput{
			IndexName: index(name), Select: types.SelectAllProjectedAttributes,
		})
		query(name+" ALL_ATTRIBUTES", &dynamodb.QueryInput{IndexName: index(name), Select: types.SelectAllAttributes})
		query(name+" without Select", &dynamodb.QueryInput{IndexName: index(name)})
		query(name+" COUNT", &dynamodb.QueryInput{IndexName: index(name), Select: types.SelectCount})
		query(name+" AttributesToGet", &dynamodb.QueryInput{IndexName: index(name), AttributesToGet: []string{"a", "sk"}})
	}

	for _, name := range []string{"keys", "include", "local"} {
		query(name+" ProjectionExpression", &dynamodb.QueryInput{
			IndexName: index(name), ProjectionExpression: aws.String("sk, b, a"),
		})
	}

	query("ALL_ATTRIBUTES with AttributesToGet", &dynamodb.QueryInput{
		Select: types.SelectAllAttributes, AttributesToGet: []string{"a"},
	})
	scan("Scan of an unknown index", &dynamodb.ScanInput{IndexName: index("nothing")})
	scan("Scan keys without Select", &dynamodb.ScanInput{IndexName: index("keys")})
	scan("Scan keys ALL_PROJECTED_ATTRIBUTES", &dynamodb.ScanInput{
		IndexName: index("keys"), Select: types.SelectAllProjectedAttributes,
	})
	scan("Scan keys ALL_ATTRIBUTES", &dynamodb.ScanInput{IndexName: index("keys"), Select: types.SelectAllAttributes})

	golden.New(t).Assert(t.Name(), result)
}
