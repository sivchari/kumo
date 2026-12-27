//go:build integration

package integration

import (
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/sivchari/golden"
)

func TestDynamoDB_UndefinedPlaceholders(t *testing.T) {
	client, table := newExpressionTable(t, types.ScalarAttributeTypeS)
	key := map[string]types.AttributeValue{"pk": dynamoDBString("p"), "sk": dynamoDBString("s")}
	value := map[string]types.AttributeValue{":p": dynamoDBString("p")}
	result := map[string]string{}

	_, err := client.PutItem(t.Context(), &dynamodb.PutItemInput{
		TableName: aws.String(table), Item: key, ConditionExpression: aws.String("attribute_not_exists(#n)"),
	})
	result["PutItem name"] = dynamoDBOutcome(t, err)

	_, err = client.DeleteItem(t.Context(), &dynamodb.DeleteItemInput{
		TableName: aws.String(table), Key: key, ConditionExpression: aws.String("a = :missing"),
	})
	result["DeleteItem value"] = dynamoDBOutcome(t, err)

	_, err = client.UpdateItem(t.Context(), &dynamodb.UpdateItemInput{
		TableName: aws.String(table), Key: key, UpdateExpression: aws.String("SET a = :p"),
		ConditionExpression: aws.String("#n.b[0] = :p"), ExpressionAttributeValues: value,
	})
	result["UpdateItem nested name"] = dynamoDBOutcome(t, err)

	_, err = client.Scan(t.Context(), &dynamodb.ScanInput{
		TableName: aws.String(table), FilterExpression: aws.String("a.#n = :p"), ExpressionAttributeValues: value,
	})
	result["Scan filter name"] = dynamoDBOutcome(t, err)

	_, err = client.Query(t.Context(), &dynamodb.QueryInput{
		TableName: aws.String(table), KeyConditionExpression: aws.String("#k = :p"), ExpressionAttributeValues: value,
	})
	result["Query key condition name"] = dynamoDBOutcome(t, err)

	_, err = client.Query(t.Context(), &dynamodb.QueryInput{
		TableName: aws.String(table), KeyConditionExpression: aws.String("pk = :p"),
		FilterExpression: aws.String("size(a) > :n"), ExpressionAttributeValues: value,
	})
	result["Query filter value"] = dynamoDBOutcome(t, err)

	_, err = client.TransactWriteItems(t.Context(), &dynamodb.TransactWriteItemsInput{
		TransactItems: []types.TransactWriteItem{{ConditionCheck: &types.ConditionCheck{
			TableName: aws.String(table), Key: key, ConditionExpression: aws.String("attribute_exists(#n)"),
		}}},
	})
	result["TransactWriteItems name"] = dynamoDBOutcome(t, err)

	golden.New(t).Assert(t.Name(), result)
}
