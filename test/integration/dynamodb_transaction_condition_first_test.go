//go:build integration

package integration

import (
	"errors"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/sivchari/golden"
)

// TestDynamoDB_TransactionConditionBeforeUpdate covers a transaction update
// that cannot be applied to its item: a false condition cancels it first.
func TestDynamoDB_TransactionConditionBeforeUpdate(t *testing.T) {
	client, table := newLegacyItems(t)
	result := map[string]string{}
	number := &types.AttributeValueMemberN{Value: "1"}
	one := dynamoDBNumberSet("1")

	cases := []struct {
		label, condition, update string
		values                   map[string]types.AttributeValue
	}{
		{"ADD a number to a string", "attribute_not_exists(s)", "ADD s :v", map[string]types.AttributeValue{":v": number}},
		{"DELETE another type of set", "attribute_not_exists(ss)", "DELETE ss :v", map[string]types.AttributeValue{":v": one}},
		{"SET from a missing attribute", "attribute_not_exists(s)", "SET n = zz + :v", map[string]types.AttributeValue{":v": number}},
		{"SET into a missing map", "attribute_not_exists(s)", "SET zz.a = :v", map[string]types.AttributeValue{":v": number}},
		{"ADD with the condition true", "attribute_exists(s)", "ADD s :v", map[string]types.AttributeValue{":v": number}},
		{"undefined value", "attribute_not_exists(s)", "SET n = :none", nil},
		{"syntax error", "attribute_not_exists(s)", "SET n = = :v", map[string]types.AttributeValue{":v": number}},
	}

	for _, c := range cases {
		_, err := client.TransactWriteItems(t.Context(), &dynamodb.TransactWriteItemsInput{
			TransactItems: []types.TransactWriteItem{{Update: &types.Update{
				TableName: aws.String(table), Key: legacyKey("a"), ConditionExpression: aws.String(c.condition),
				UpdateExpression: aws.String(c.update), ExpressionAttributeValues: c.values,
			}}},
		})
		result[c.label] = dynamoDBOutcome(t, err)

		if cancelled := (*types.TransactionCanceledException)(nil); errors.As(err, &cancelled) {
			result[c.label+" reason"] = aws.ToString(cancelled.CancellationReasons[0].Code)
		}
	}

	golden.New(t).Assert(t.Name(), result)
}
