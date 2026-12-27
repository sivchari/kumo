//go:build integration

package integration

import (
	"context"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/sivchari/golden"
)

// legacyQuery creates a table keyed on hash and sortKey, queries it with
// KeyConditions on both and returns the sort keys found, or the error.
func legacyQuery(t *testing.T, client *dynamodb.Client, hash, sortKey string) string {
	t.Helper()

	table := uniqueName("test-legacy-names")

	_, err := client.CreateTable(t.Context(), &dynamodb.CreateTableInput{
		TableName: aws.String(table),
		KeySchema: []types.KeySchemaElement{
			{AttributeName: aws.String(hash), KeyType: types.KeyTypeHash},
			{AttributeName: aws.String(sortKey), KeyType: types.KeyTypeRange},
		},
		AttributeDefinitions: []types.AttributeDefinition{
			{AttributeName: aws.String(hash), AttributeType: types.ScalarAttributeTypeS},
			{AttributeName: aws.String(sortKey), AttributeType: types.ScalarAttributeTypeS},
		},
		BillingMode: types.BillingModePayPerRequest,
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteTable(context.Background(), &dynamodb.DeleteTableInput{TableName: aws.String(table)})
	})

	for _, key := range [][2]string{{"p", "x1"}, {"p", "y1"}, {"q", "x2"}} {
		_, err = client.PutItem(t.Context(), &dynamodb.PutItemInput{
			TableName: aws.String(table),
			Item: map[string]types.AttributeValue{
				hash: dynamoDBString(key[0]), sortKey: dynamoDBString(key[1]),
			},
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	out, err := client.Query(t.Context(), &dynamodb.QueryInput{
		TableName: aws.String(table),
		KeyConditions: map[string]types.Condition{
			hash: {
				ComparisonOperator: types.ComparisonOperatorEq,
				AttributeValueList: []types.AttributeValue{dynamoDBString("p")},
			},
			sortKey: {
				ComparisonOperator: types.ComparisonOperatorBetween,
				AttributeValueList: []types.AttributeValue{dynamoDBString("x"), dynamoDBString("xz")},
			},
		},
	})
	if err != nil {
		return dynamoDBOutcome(t, err)
	}

	found := []string{}

	for _, item := range out.Items {
		if value, ok := item[sortKey].(*types.AttributeValueMemberS); ok {
			found = append(found, value.Value)
		}
	}

	return "found " + strings.Join(found, " ")
}

// The legacy parameters name attributes outside of an expression, so any name
// works, even one an expression could only use through a placeholder.
func TestDynamoDB_LegacyParameterNames(t *testing.T) {
	client := newDynamoDBClient(t)
	result := map[string]string{}

	for _, name := range []string{
		"plain", "and", "or", "not", "in", "between", "size",
		"a.b", "a,b", "a=b", "a<b", "a>b", "a(b", "a)b", "a b", "a[0]", "#a", ":a",
	} {
		result["KeyConditions "+name] = legacyQuery(t, client, name, name+"_s")
	}

	table := uniqueName("test-legacy-updates")

	_, err := client.CreateTable(t.Context(), &dynamodb.CreateTableInput{
		TableName:            aws.String(table),
		KeySchema:            []types.KeySchemaElement{{AttributeName: aws.String("pk"), KeyType: types.KeyTypeHash}},
		AttributeDefinitions: []types.AttributeDefinition{{AttributeName: aws.String("pk"), AttributeType: types.ScalarAttributeTypeS}},
		BillingMode:          types.BillingModePayPerRequest,
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteTable(context.Background(), &dynamodb.DeleteTableInput{TableName: aws.String(table)})
	})

	updates := map[string]types.AttributeValueUpdate{}
	for _, name := range []string{"and", "a.b", "a,b", "a=b", "a(b"} {
		updates[name] = types.AttributeValueUpdate{Action: types.AttributeActionPut, Value: dynamoDBString(name)}
	}

	out, err := client.UpdateItem(t.Context(), &dynamodb.UpdateItemInput{
		TableName: aws.String(table), Key: map[string]types.AttributeValue{"pk": dynamoDBString("p")},
		AttributeUpdates: updates, ReturnValues: types.ReturnValueAllNew,
	})
	result["AttributeUpdates"] = dynamoDBOutcome(t, err)

	if err == nil {
		for name, value := range out.Attributes {
			if s, ok := value.(*types.AttributeValueMemberS); ok {
				result["AttributeUpdates stored "+name] = s.Value
			}
		}
	}

	golden.New(t).Assert(t.Name(), result)
}
