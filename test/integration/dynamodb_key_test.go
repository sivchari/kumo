//go:build integration

package integration

import (
	"context"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/sivchari/golden"
)

// createKeyTable creates a table keyed by "pk" of hashType and, unless
// rangeType is empty, "sk" of rangeType, and deletes it after the test.
func createKeyTable(t *testing.T, client *dynamodb.Client, name string, hashType, rangeType types.ScalarAttributeType) {
	t.Helper()

	input := &dynamodb.CreateTableInput{
		TableName:            aws.String(name),
		BillingMode:          types.BillingModePayPerRequest,
		KeySchema:            []types.KeySchemaElement{{AttributeName: aws.String("pk"), KeyType: types.KeyTypeHash}},
		AttributeDefinitions: []types.AttributeDefinition{{AttributeName: aws.String("pk"), AttributeType: hashType}},
	}

	if rangeType != "" {
		input.KeySchema = append(input.KeySchema,
			types.KeySchemaElement{AttributeName: aws.String("sk"), KeyType: types.KeyTypeRange})
		input.AttributeDefinitions = append(input.AttributeDefinitions,
			types.AttributeDefinition{AttributeName: aws.String("sk"), AttributeType: rangeType})
	}

	if _, err := client.CreateTable(t.Context(), input); err != nil {
		t.Fatalf("failed to create table: %v", err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteTable(context.Background(), &dynamodb.DeleteTableInput{TableName: aws.String(name)})
	})
}

func stringValue(s string) types.AttributeValue {
	return &types.AttributeValueMemberS{Value: s}
}

func TestDynamoDB_KeySeparatorInStringKeys(t *testing.T) {
	client := newDynamoDBClient(t)
	ctx := t.Context()
	tableName := "test-key-separator"

	createKeyTable(t, client, tableName, types.ScalarAttributeTypeS, types.ScalarAttributeTypeS)

	// Two primary keys that read the same once their parts are joined.
	for _, key := range [][2]string{{"a|S:b", "c"}, {"a", "b|S:c"}} {
		if _, err := client.PutItem(ctx, &dynamodb.PutItemInput{
			TableName: aws.String(tableName),
			Item:      map[string]types.AttributeValue{"pk": stringValue(key[0]), "sk": stringValue(key[1])},
		}); err != nil {
			t.Fatal(err)
		}
	}

	out, err := client.Scan(ctx, &dynamodb.ScanInput{TableName: aws.String(tableName)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name(), out)
}
