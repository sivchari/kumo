//go:build integration

package integration

import (
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/sivchari/golden"
)

func TestDynamoDB_ConditionalOperatorRefusals(t *testing.T) {
	client, table := newLegacyItems(t)
	result := map[string]string{}
	one := map[string]types.Condition{"s": legacyCondition("NOT_NULL")}

	for label, input := range map[string]*dynamodb.ScanInput{
		"without a filter":                   {ConditionalOperator: "AND"},
		"unknown without a filter":           {ConditionalOperator: "XOR"},
		"with an empty filter":               {ConditionalOperator: "OR", ScanFilter: map[string]types.Condition{}},
		"unknown with one condition":         {ConditionalOperator: "XOR", ScanFilter: one},
		"unknown with two conditions":        {ConditionalOperator: "XOR", ScanFilter: map[string]types.Condition{"s": one["s"], "n": one["s"]}},
		"with AttributesToGet and no filter": {ConditionalOperator: "AND", AttributesToGet: []string{"s"}},
	} {
		input.TableName = aws.String(table)
		_, err := client.Scan(t.Context(), input)
		result["Scan "+label] = dynamoDBOutcome(t, err)
	}

	_, err := client.Query(t.Context(), &dynamodb.QueryInput{
		TableName: aws.String(table), ConditionalOperator: "AND",
		KeyConditions: map[string]types.Condition{"pk": legacyCondition("EQ", dynamoDBString("p"))},
	})
	result["Query with KeyConditions and no QueryFilter"] = dynamoDBOutcome(t, err)

	_, err = client.PutItem(t.Context(), &dynamodb.PutItemInput{
		TableName: aws.String(table), Item: legacyKey("d"), ConditionalOperator: "AND",
	})
	result["PutItem without Expected"] = dynamoDBOutcome(t, err)

	golden.New(t).Assert(t.Name(), result)
}
