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

// TestDynamoDB_TableLifecycle creates a table, creates it again, describes it
// and deletes it.
func TestDynamoDB_TableLifecycle(t *testing.T) {
	client := newDynamoDBClient(t)
	ctx := t.Context()
	table := aws.String(uniqueName("test-table-lifecycle"))
	input := &dynamodb.CreateTableInput{
		TableName:                 table,
		KeySchema:                 dynamoDBKeySchema("pk"),
		AttributeDefinitions:      dynamoDBStringDefinitions("pk"),
		BillingMode:               types.BillingModePayPerRequest,
		DeletionProtectionEnabled: aws.Bool(true),
	}
	opts := golden.WithIgnoreFields("TableName", "TableArn", "TableId", "CreationDateTime", "ResultMetadata", "LastUpdateDateTime")

	created, err := client.CreateTable(ctx, input)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		ctx := context.Background()
		_, _ = client.UpdateTable(ctx, &dynamodb.UpdateTableInput{TableName: table, DeletionProtectionEnabled: aws.Bool(false)})
		_, _ = client.DeleteTable(ctx, &dynamodb.DeleteTableInput{TableName: table})
	})

	golden.New(t, opts).Assert(t.Name()+"_create", created)

	_, again := client.CreateTable(ctx, input)

	described, err := client.DescribeTable(ctx, &dynamodb.DescribeTableInput{TableName: table})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, opts).Assert(t.Name()+"_describe", described)

	other := aws.String(uniqueName("test-table-lifecycle-deleted"))
	input.TableName, input.DeletionProtectionEnabled = other, nil

	if _, err := client.CreateTable(ctx, input); err != nil {
		t.Fatal(err)
	}

	if _, err := client.DeleteTable(ctx, &dynamodb.DeleteTableInput{TableName: other}); err != nil {
		t.Fatal(err)
	}

	_, gone := client.DescribeTable(ctx, &dynamodb.DescribeTableInput{TableName: other})

	golden.New(t).Assert(t.Name()+"_errors", map[string]any{
		"create again":   apiErrorOf(t, again)["Code"],
		"describe after": apiErrorOf(t, gone)["Code"],
	})
}
