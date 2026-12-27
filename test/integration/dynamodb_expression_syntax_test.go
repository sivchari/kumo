//go:build integration

package integration

import (
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/sivchari/golden"
)

// usedValues returns those of the placeholders ":v", ":w" (strings) and ":n"
// (a number) that the expression refers to.
func usedValues(expression string) map[string]types.AttributeValue {
	values := map[string]types.AttributeValue{}

	for name, value := range map[string]types.AttributeValue{
		":v": dynamoDBString("v"), ":w": dynamoDBString("w"), ":n": &types.AttributeValueMemberN{Value: "1"},
	} {
		if strings.Contains(expression, name) {
			values[name] = value
		}
	}

	if len(values) == 0 {
		return nil
	}

	return values
}

func TestDynamoDB_ConditionExpressionSyntax(t *testing.T) {
	client, table := newExpressionTable(t, types.ScalarAttributeTypeS)
	expressions := []string{
		// Accepted.
		"a=:v",
		"(a = :v) AND (NOT b <> :w OR size(c) > :n)",
		"a between :v and :w",
		"a IN (:v, :w)",
		"begins_with (a, :v) Or contains(b . c [0], :v)",
		"NOT NOT attribute_exists(a) OR attribute_not_exists(b)",
		"size(a) BETWEEN :n AND :n OR :v = a",
		"size(a) = size(b) OR a<>:v",
		// Refused.
		"a = :v b",
		"a = :v)",
		"((a = :v)",
		"a = = :v",
		"a = :v AND",
		"attribute_exists(a) attribute_exists(b)",
		"begins_with(a :v)",
		"a",
		"size(a)",
		"a = :v,",
		"foo(a)",
		"attribute_exists()",
		"begins_with(a)",
		"attribute_exists(:v)",
		"a = attribute_exists(b)",
		"a IN ()",
		"size(a) > :v",
	}

	result := map[string]string{}

	for _, expression := range expressions {
		_, err := client.PutItem(t.Context(), &dynamodb.PutItemInput{
			TableName:                 aws.String(table),
			Item:                      map[string]types.AttributeValue{"pk": dynamoDBString(expression), "sk": dynamoDBString("s")},
			ConditionExpression:       aws.String(expression),
			ExpressionAttributeValues: usedValues(expression),
		})
		result[expression] = dynamoDBOutcome(t, err)
	}

	// An expression that does not parse refuses a transaction as a request,
	// not as a cancellation.
	_, err := client.TransactWriteItems(t.Context(), &dynamodb.TransactWriteItemsInput{
		TransactItems: []types.TransactWriteItem{{ConditionCheck: &types.ConditionCheck{
			TableName:                 aws.String(table),
			Key:                       map[string]types.AttributeValue{"pk": dynamoDBString("p"), "sk": dynamoDBString("s")},
			ConditionExpression:       aws.String("a = :v b"),
			ExpressionAttributeValues: usedValues(":v"),
		}}},
	})
	result["transaction: a = :v b"] = dynamoDBOutcome(t, err)

	golden.New(t).Assert(t.Name(), result)
}

func TestDynamoDB_ReadExpressionSyntax(t *testing.T) {
	client, table := newExpressionTable(t, types.ScalarAttributeTypeS)
	result := map[string]string{}

	_, err := client.Scan(t.Context(), &dynamodb.ScanInput{
		TableName: aws.String(table), FilterExpression: aws.String("a = :v extra"),
		ExpressionAttributeValues: usedValues(":v"),
	})
	result["filter of an empty table"] = dynamoDBOutcome(t, err)

	_, err = client.Query(t.Context(), &dynamodb.QueryInput{
		TableName: aws.String(table), KeyConditionExpression: aws.String("pk = :v sk = :v"),
		ExpressionAttributeValues: usedValues(":v"),
	})
	result["key condition"] = dynamoDBOutcome(t, err)

	for _, projection := range []string{"a, b.c[0]", "a b", "a,,b", "a,", "a[x]"} {
		_, err = client.Scan(t.Context(), &dynamodb.ScanInput{
			TableName: aws.String(table), ProjectionExpression: aws.String(projection),
		})
		result["projection "+projection] = dynamoDBOutcome(t, err)
	}

	golden.New(t).Assert(t.Name(), result)
}
