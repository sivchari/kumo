//go:build integration

package integration

import (
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/sivchari/golden"
)

// A start key of another partition is refused however the key condition is
// written.
func TestDynamoDB_QueryStartKeyOfAnotherPartition(t *testing.T) {
	client, table := newExpressionTable(t, types.ScalarAttributeTypeS)
	values := map[string]types.AttributeValue{":p": dynamoDBString("p"), ":s": dynamoDBString("a")}
	result := map[string]string{}

	for _, condition := range []string{
		"pk = :p AND sk > :s",
		"pk = :p\nAND sk > :s",
		"(pk = :p) AND (sk > :s)",
		"sk > :s and\n:p=pk",
	} {
		for _, partition := range []string{"p", "other"} {
			_, err := client.Query(t.Context(), &dynamodb.QueryInput{
				TableName: aws.String(table), KeyConditionExpression: aws.String(condition),
				ExpressionAttributeValues: values,
				ExclusiveStartKey: map[string]types.AttributeValue{
					"pk": dynamoDBString(partition), "sk": dynamoDBString("b"),
				},
			})
			result[condition+" from "+partition] = dynamoDBOutcome(t, err)
		}
	}

	golden.New(t).Assert(t.Name(), result)
}
