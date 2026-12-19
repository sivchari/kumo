//go:build integration

package integration

import (
	"context"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/backup"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	dynamodbtypes "github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/aws/aws-sdk-go-v2/service/ecr"
	"github.com/aws/aws-sdk-go-v2/service/ecs"
	"github.com/aws/aws-sdk-go-v2/service/eventbridge"
	"github.com/aws/aws-sdk-go-v2/service/iam"
	"github.com/aws/aws-sdk-go-v2/service/kms"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
	"github.com/aws/aws-sdk-go-v2/service/sns"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	sqstypes "github.com/aws/aws-sdk-go-v2/service/sqs/types"
	"github.com/aws/aws-sdk-go-v2/service/sts"
)

const (
	accountIDTestPrefix = "account-id-test"
	accountIDDigits     = 12

	// arnAccountIndex is the position of the account ID in a colon-separated ARN.
	arnAccountIndex = 4
)

// arnAccountID returns the account ID segment of an ARN.
func arnAccountID(t *testing.T, arn string) string {
	t.Helper()

	parts := strings.Split(arn, ":")
	if len(parts) <= arnAccountIndex {
		t.Fatalf("ARN %q has no account ID segment", arn)
	}

	return parts[arnAccountIndex]
}

// TestAccountID_ServicesAgreeWithSTS verifies that the account ID in the ARNs
// every service builds equals the one STS GetCallerIdentity reports, which is
// what KUMO_ACCOUNT_ID overrides.
func TestAccountID_ServicesAgreeWithSTS(t *testing.T) {
	ctx := t.Context()

	identity, err := newSTSClient(t).GetCallerIdentity(ctx, &sts.GetCallerIdentityInput{})
	if err != nil {
		t.Fatal(err)
	}

	want := aws.ToString(identity.Account)
	if len(want) != accountIDDigits {
		t.Fatalf("GetCallerIdentity account = %q, want %d digits", want, accountIDDigits)
	}

	if got := arnAccountID(t, aws.ToString(identity.Arn)); got != want {
		t.Errorf("GetCallerIdentity ARN account = %q, want %q", got, want)
	}

	tests := []struct {
		name string
		arn  func(ctx context.Context, t *testing.T) string
	}{
		{name: "IAM CreateRole", arn: createRoleARN},
		{name: "SQS QueueArn", arn: createQueueARN},
		{name: "SNS CreateTopic", arn: createTopicARN},
		{name: "KMS CreateKey", arn: createKeyARN},
		{name: "SecretsManager CreateSecret", arn: createSecretARN},
		{name: "EventBridge PutRule", arn: putRuleARN},
		{name: "DynamoDB CreateTable", arn: createTableARN},
		{name: "ECS CreateCluster", arn: createClusterARN},
		{name: "ECR CreateRepository", arn: createRepositoryARN},
		{name: "Backup CreateBackupVault", arn: createBackupVaultARN},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			arn := tt.arn(ctx, t)

			if got := arnAccountID(t, arn); got != want {
				t.Errorf("ARN %q has account %q, want %q", arn, got, want)
			}
		})
	}
}

func createRoleARN(ctx context.Context, t *testing.T) string {
	t.Helper()

	client := newIAMClient(t)
	name := accountIDTestPrefix + "-role"

	out, err := client.CreateRole(ctx, &iam.CreateRoleInput{
		RoleName:                 aws.String(name),
		AssumeRolePolicyDocument: aws.String(`{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Principal":{"Service":"lambda.amazonaws.com"},"Action":"sts:AssumeRole"}]}`),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteRole(context.Background(), &iam.DeleteRoleInput{RoleName: aws.String(name)})
	})

	return aws.ToString(out.Role.Arn)
}

func createQueueARN(ctx context.Context, t *testing.T) string {
	t.Helper()

	client := newSQSClient(t)

	created, err := client.CreateQueue(ctx, &sqs.CreateQueueInput{QueueName: aws.String(accountIDTestPrefix + "-queue")})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteQueue(context.Background(), &sqs.DeleteQueueInput{QueueUrl: created.QueueUrl})
	})

	attrs, err := client.GetQueueAttributes(ctx, &sqs.GetQueueAttributesInput{
		QueueUrl:       created.QueueUrl,
		AttributeNames: []sqstypes.QueueAttributeName{sqstypes.QueueAttributeNameQueueArn},
	})
	if err != nil {
		t.Fatal(err)
	}

	return attrs.Attributes[string(sqstypes.QueueAttributeNameQueueArn)]
}

func createTopicARN(ctx context.Context, t *testing.T) string {
	t.Helper()

	client := newSNSClient(t)

	out, err := client.CreateTopic(ctx, &sns.CreateTopicInput{Name: aws.String(accountIDTestPrefix + "-topic")})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteTopic(context.Background(), &sns.DeleteTopicInput{TopicArn: out.TopicArn})
	})

	return aws.ToString(out.TopicArn)
}

func createKeyARN(ctx context.Context, t *testing.T) string {
	t.Helper()

	client := newKMSClient(t)

	out, err := client.CreateKey(ctx, &kms.CreateKeyInput{Description: aws.String(accountIDTestPrefix)})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.ScheduleKeyDeletion(context.Background(), &kms.ScheduleKeyDeletionInput{
			KeyId:               out.KeyMetadata.KeyId,
			PendingWindowInDays: aws.Int32(7),
		})
	})

	return aws.ToString(out.KeyMetadata.Arn)
}

func createSecretARN(ctx context.Context, t *testing.T) string {
	t.Helper()

	client := newSecretsManagerClient(t)
	name := accountIDTestPrefix + "-secret"

	out, err := client.CreateSecret(ctx, &secretsmanager.CreateSecretInput{
		Name:         aws.String(name),
		SecretString: aws.String("value"),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteSecret(context.Background(), &secretsmanager.DeleteSecretInput{
			SecretId:                   aws.String(name),
			ForceDeleteWithoutRecovery: aws.Bool(true),
		})
	})

	return aws.ToString(out.ARN)
}

func putRuleARN(ctx context.Context, t *testing.T) string {
	t.Helper()

	client := newEventBridgeClient(t)
	name := accountIDTestPrefix + "-rule"

	out, err := client.PutRule(ctx, &eventbridge.PutRuleInput{
		Name:         aws.String(name),
		EventPattern: aws.String(`{"source": ["account-id.test"]}`),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteRule(context.Background(), &eventbridge.DeleteRuleInput{Name: aws.String(name)})
	})

	return aws.ToString(out.RuleArn)
}

func createTableARN(ctx context.Context, t *testing.T) string {
	t.Helper()

	client := newDynamoDBClient(t)
	name := accountIDTestPrefix + "-table"

	out, err := client.CreateTable(ctx, &dynamodb.CreateTableInput{
		TableName: aws.String(name),
		KeySchema: []dynamodbtypes.KeySchemaElement{
			{AttributeName: aws.String("pk"), KeyType: dynamodbtypes.KeyTypeHash},
		},
		AttributeDefinitions: []dynamodbtypes.AttributeDefinition{
			{AttributeName: aws.String("pk"), AttributeType: dynamodbtypes.ScalarAttributeTypeS},
		},
		BillingMode: dynamodbtypes.BillingModePayPerRequest,
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteTable(context.Background(), &dynamodb.DeleteTableInput{TableName: aws.String(name)})
	})

	return aws.ToString(out.TableDescription.TableArn)
}

func createClusterARN(ctx context.Context, t *testing.T) string {
	t.Helper()

	client := newECSClient(t)
	name := accountIDTestPrefix + "-cluster"

	out, err := client.CreateCluster(ctx, &ecs.CreateClusterInput{ClusterName: aws.String(name)})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteCluster(context.Background(), &ecs.DeleteClusterInput{Cluster: aws.String(name)})
	})

	return aws.ToString(out.Cluster.ClusterArn)
}

func createRepositoryARN(ctx context.Context, t *testing.T) string {
	t.Helper()

	client := newECRClient(t)
	name := accountIDTestPrefix + "-repository"

	out, err := client.CreateRepository(ctx, &ecr.CreateRepositoryInput{RepositoryName: aws.String(name)})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteRepository(context.Background(), &ecr.DeleteRepositoryInput{
			RepositoryName: aws.String(name),
			Force:          true,
		})
	})

	return aws.ToString(out.Repository.RepositoryArn)
}

func createBackupVaultARN(ctx context.Context, t *testing.T) string {
	t.Helper()

	client := newBackupClient(t)
	name := accountIDTestPrefix + "-vault"

	out, err := client.CreateBackupVault(ctx, &backup.CreateBackupVaultInput{BackupVaultName: aws.String(name)})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteBackupVault(context.Background(), &backup.DeleteBackupVaultInput{BackupVaultName: aws.String(name)})
	})

	return aws.ToString(out.BackupVaultArn)
}
