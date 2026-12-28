//go:build integration

// End-to-end goldens for the generated kumo CLI (cli/gen_*.go, see
// cmd/cli-gen). These drive the actual kumo binary as a subprocess and
// exercise a representative create + data-plane read/write per migrated
// service, in addition to the direct SDK coverage in the other _test.go
// files in this package.
package integration

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/acm"
	"github.com/aws/aws-sdk-go-v2/service/acmpca"
	"github.com/aws/aws-sdk-go-v2/service/cloudfront"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	ddbtypes "github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/ec2/types"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/aws/aws-sdk-go-v2/service/eventbridge"
	"github.com/aws/aws-sdk-go-v2/service/iam"
	"github.com/aws/aws-sdk-go-v2/service/kinesis"
	"github.com/aws/aws-sdk-go-v2/service/kms"
	"github.com/aws/aws-sdk-go-v2/service/lambda"
	"github.com/aws/aws-sdk-go-v2/service/ram"
	"github.com/aws/aws-sdk-go-v2/service/route53"
	route53Types "github.com/aws/aws-sdk-go-v2/service/route53/types"
	"github.com/aws/aws-sdk-go-v2/service/sesv2"
	"github.com/aws/aws-sdk-go-v2/service/sns"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	"github.com/sivchari/golden"
)

func TestCLI_SQS_QueueLifecycle(t *testing.T) {
	queueName := "test-cli-sqs-queue"

	createOut := runCLI(t, "sqs", "create-queue", "--queue-name", queueName)
	created := decodeCLIJSON(t, createOut)
	golden.New(t, golden.WithIgnoreFields("QueueUrl", "ResultMetadata")).Assert(t.Name()+"_create", createOut)

	queueURL, _ := created["QueueUrl"].(string)
	if queueURL == "" {
		t.Fatalf("create-queue: no QueueUrl in output: %s", createOut)
	}

	client := newSQSClient(t)
	t.Cleanup(func() {
		_, _ = client.DeleteQueue(context.Background(), &sqs.DeleteQueueInput{
			QueueUrl: aws.String(queueURL),
		})
	})

	sendOut := runCLI(t, "sqs", "send-message", "--queue-url", queueURL, "--message-body", "Hello, CLI SQS!")
	golden.New(t, golden.WithIgnoreFields(
		"MessageId", "MD5OfMessageBody", "SequenceNumber", "ResultMetadata",
	)).Assert(t.Name()+"_send", sendOut)

	recvOut := runCLI(t, "sqs", "receive-message", "--queue-url", queueURL, "--max-number-of-messages", "1")
	golden.New(t, golden.WithIgnoreFields(
		"MessageId", "ReceiptHandle", "MD5OfBody", "ApproximateFirstReceiveTimestamp", "SentTimestamp", "ResultMetadata",
	)).Assert(t.Name()+"_receive", recvOut)
}

func TestCLI_SQS_MessageMoveTask(t *testing.T) {
	client := newSQSClient(t)
	deadURL := newSQSAttributeTestQueue(t, client, "test-cli-sqs-move-dead", nil)
	deadARN := sqsQueueARN(t, client, deadURL)
	newSQSAttributeTestQueue(t, client, "test-cli-sqs-move-source", map[string]string{
		"RedrivePolicy": `{"deadLetterTargetArn":"` + deadARN + `","maxReceiveCount":1}`,
	})

	runCLI(t, "sqs", "start-message-move-task", "--source-arn", deadARN)

	listOut := runCLI(t, "sqs", "list-message-move-tasks", "--source-arn", deadARN)
	golden.New(t, golden.WithIgnoreFields("StartedTimestamp", "ResultMetadata")).Assert(t.Name(), listOut)
}

func TestCLI_Kinesis_StreamLifecycle(t *testing.T) {
	streamName := "test-cli-kinesis-stream"

	runCLI(t, "kinesis", "create-stream", "--stream-name", streamName, "--shard-count", "1")

	client := newKinesisClient(t)
	t.Cleanup(func() {
		_, _ = client.DeleteStream(context.Background(), &kinesis.DeleteStreamInput{
			StreamName: aws.String(streamName),
		})
	})

	data := base64.StdEncoding.EncodeToString([]byte("Hello, CLI Kinesis!"))

	putOut := runCLI(t, "kinesis", "put-record", "--stream-name", streamName, "--data", data, "--partition-key", "partition-1")
	put := decodeCLIJSON(t, putOut)
	golden.New(t, golden.WithIgnoreFields("SequenceNumber", "ResultMetadata")).Assert(t.Name()+"_put", putOut)

	shardID, _ := put["ShardId"].(string)
	if shardID == "" {
		t.Fatalf("put-record: no ShardId in output: %s", putOut)
	}

	iterOut := runCLI(t, "kinesis", "get-shard-iterator",
		"--stream-name", streamName, "--shard-id", shardID, "--shard-iterator-type", "TRIM_HORIZON")
	iter := decodeCLIJSON(t, iterOut)

	shardIterator, _ := iter["ShardIterator"].(string)
	if shardIterator == "" {
		t.Fatalf("get-shard-iterator: no ShardIterator in output: %s", iterOut)
	}

	recordsOut := runCLI(t, "kinesis", "get-records", "--shard-iterator", shardIterator)
	golden.New(t, golden.WithIgnoreFields(
		"NextShardIterator", "SequenceNumber", "ApproximateArrivalTimestamp", "ResultMetadata",
	)).Assert(t.Name()+"_records", recordsOut)
}

func TestCLI_KMS_EncryptDecryptRoundtrip(t *testing.T) {
	createOut := runCLI(t, "kms", "create-key", "--description", "CLI test key", "--key-usage", "ENCRYPT_DECRYPT")
	created := decodeCLIJSON(t, createOut)
	golden.New(t, golden.WithIgnoreFields(
		"KeyId", "Arn", "CreationDate", "ResultMetadata", "CurrentKeyMaterialId",
	)).Assert(t.Name()+"_create", createOut)

	keyMetadata, _ := created["KeyMetadata"].(map[string]any)

	keyID, _ := keyMetadata["KeyId"].(string)
	if keyID == "" {
		t.Fatalf("create-key: no KeyMetadata.KeyId in output: %s", createOut)
	}

	client := newKMSClient(t)
	t.Cleanup(func() {
		_, _ = client.ScheduleKeyDeletion(context.Background(), &kms.ScheduleKeyDeletionInput{
			KeyId:               aws.String(keyID),
			PendingWindowInDays: aws.Int32(7),
		})
	})

	plaintext := "Hello, CLI KMS!"
	plaintextB64 := base64.StdEncoding.EncodeToString([]byte(plaintext))

	encryptOut := runCLI(t, "kms", "encrypt", "--key-id", keyID, "--plaintext", plaintextB64)
	encrypted := decodeCLIJSON(t, encryptOut)

	ciphertextB64, _ := encrypted["CiphertextBlob"].(string)
	if ciphertextB64 == "" {
		t.Fatalf("encrypt: no CiphertextBlob in output: %s", encryptOut)
	}

	decryptOut := runCLI(t, "kms", "decrypt", "--ciphertext-blob", ciphertextB64)
	decrypted := decodeCLIJSON(t, decryptOut)

	gotPlaintextB64, _ := decrypted["Plaintext"].(string)

	gotPlaintext, err := base64.StdEncoding.DecodeString(gotPlaintextB64)
	if err != nil {
		t.Fatalf("decode decrypted plaintext: %v", err)
	}

	if string(gotPlaintext) != plaintext {
		t.Errorf("plaintext mismatch: got %q, want %q", gotPlaintext, plaintext)
	}
}

func TestCLI_KMS_KeyRotation(t *testing.T) {
	createOut := runCLI(t, "kms", "create-key", "--description", "CLI rotation key")
	created := decodeCLIJSON(t, createOut)

	keyMetadata, _ := created["KeyMetadata"].(map[string]any)

	keyID, _ := keyMetadata["KeyId"].(string)
	if keyID == "" {
		t.Fatalf("create-key: no KeyMetadata.KeyId in output: %s", createOut)
	}

	client := newKMSClient(t)
	t.Cleanup(func() {
		_, _ = client.ScheduleKeyDeletion(context.Background(), &kms.ScheduleKeyDeletionInput{
			KeyId:               aws.String(keyID),
			PendingWindowInDays: aws.Int32(7),
		})
	})

	runCLI(t, "kms", "enable-key-rotation", "--key-id", keyID, "--rotation-period-in-days", "180")

	statusOut := runCLI(t, "kms", "get-key-rotation-status", "--key-id", keyID)
	golden.New(t, golden.WithIgnoreFields(
		"KeyId", "NextRotationDate", "ResultMetadata",
	)).Assert(t.Name()+"_enabled", statusOut)

	runCLI(t, "kms", "disable-key-rotation", "--key-id", keyID)

	statusOut = runCLI(t, "kms", "get-key-rotation-status", "--key-id", keyID)
	golden.New(t, golden.WithIgnoreFields(
		"KeyId", "NextRotationDate", "ResultMetadata",
	)).Assert(t.Name()+"_disabled", statusOut)

	randomOut := runCLI(t, "kms", "generate-random", "--number-of-bytes", "16")

	randomB64, _ := decodeCLIJSON(t, randomOut)["Plaintext"].(string)

	random, err := base64.StdEncoding.DecodeString(randomB64)
	if err != nil {
		t.Fatalf("decode generate-random plaintext: %v", err)
	}

	if len(random) != 16 {
		t.Errorf("generate-random returned %d bytes, want 16", len(random))
	}
}

func TestCLI_KMS_Grants(t *testing.T) {
	createOut := runCLI(t, "kms", "create-key", "--description", "CLI grants key")

	keyMetadata, _ := decodeCLIJSON(t, createOut)["KeyMetadata"].(map[string]any)

	keyID, _ := keyMetadata["KeyId"].(string)
	if keyID == "" {
		t.Fatalf("create-key: no KeyMetadata.KeyId in output: %s", createOut)
	}

	client := newKMSClient(t)
	t.Cleanup(func() {
		_, _ = client.ScheduleKeyDeletion(context.Background(), &kms.ScheduleKeyDeletionInput{
			KeyId:               aws.String(keyID),
			PendingWindowInDays: aws.Int32(7),
		})
	})

	grantOut := runCLI(t, "kms", "create-grant",
		"--key-id", keyID,
		"--grantee-principal", "arn:aws:iam::123456789012:role/cli-grantee",
		"--retiring-principal", "arn:aws:iam::123456789012:user/cli-retiring-"+keyID,
		"--operations", "Encrypt", "--operations", "Decrypt",
		"--name", "cli-grant")
	golden.New(t, golden.WithIgnoreFields("GrantId", "GrantToken", "ResultMetadata")).Assert(t.Name()+"_create", grantOut)

	created := decodeCLIJSON(t, grantOut)

	grantID, _ := created["GrantId"].(string)
	grantToken, _ := created["GrantToken"].(string)

	if grantID == "" || grantToken == "" {
		t.Fatalf("create-grant: no GrantId or GrantToken in output: %s", grantOut)
	}

	listOut := runCLI(t, "kms", "list-grants", "--key-id", keyID)
	golden.New(t, golden.WithIgnoreFields(
		"KeyId", "GrantId", "CreationDate", "IssuingAccount", "RetiringPrincipal", "ResultMetadata",
	)).Assert(t.Name()+"_list", listOut)

	retirableOut := runCLI(t, "kms", "list-retirable-grants", "--retiring-principal", "arn:aws:iam::123456789012:user/cli-retiring-"+keyID)

	if grants, _ := decodeCLIJSON(t, retirableOut)["Grants"].([]any); len(grants) != 1 {
		t.Errorf("list-retirable-grants returned %d grants, want 1: %s", len(grants), retirableOut)
	}

	runCLI(t, "kms", "retire-grant", "--grant-token", grantToken)
	assertCLIGrantCount(t, keyID, 0, "retire-grant")

	revoked := runCLI(t, "kms", "create-grant",
		"--key-id", keyID,
		"--grantee-principal", "arn:aws:iam::123456789012:role/cli-grantee",
		"--operations", "Encrypt")

	revokedID, _ := decodeCLIJSON(t, revoked)["GrantId"].(string)
	assertCLIGrantCount(t, keyID, 1, "create-grant")

	runCLI(t, "kms", "revoke-grant", "--key-id", keyID, "--grant-id", revokedID)
	assertCLIGrantCount(t, keyID, 0, "revoke-grant")
}

// assertCLIGrantCount fails the test unless list-grants reports want grants on keyID.
func assertCLIGrantCount(t *testing.T, keyID string, want int, after string) {
	t.Helper()

	grants, _ := decodeCLIJSON(t, runCLI(t, "kms", "list-grants", "--key-id", keyID))["Grants"].([]any)
	if len(grants) != want {
		t.Errorf("grants after %s = %d, want %d", after, len(grants), want)
	}
}

func TestCLI_DynamoDB_CreateTableAndListTables(t *testing.T) {
	tableName := "test-cli-dynamodb-table"

	createOut := runCLI(t, "dynamodb", "create-table",
		"--table-name", tableName,
		"--attribute-definitions", "attribute-name=pk,attribute-type=S",
		"--key-schema", "attribute-name=pk,key-type=HASH",
		"--billing-mode", "PAY_PER_REQUEST",
	)
	golden.New(t, golden.WithIgnoreFields(
		"TableArn", "TableId", "CreationDateTime", "ResultMetadata", "LastUpdateDateTime",
	)).Assert(t.Name()+"_create", createOut)

	client := newDynamoDBClient(t)
	t.Cleanup(func() {
		_, _ = client.DeleteTable(context.Background(), &dynamodb.DeleteTableInput{
			TableName: aws.String(tableName),
		})
	})

	listOut := runCLI(t, "dynamodb", "list-tables")
	list := decodeCLIJSON(t, listOut)

	names, _ := list["TableNames"].([]any)

	found := false

	for _, n := range names {
		if s, ok := n.(string); ok && s == tableName {
			found = true

			break
		}
	}

	if !found {
		t.Errorf("table %s not found in list-tables output: %s", tableName, listOut)
	}
}

func TestCLI_DynamoDBStreams_ListStreams(t *testing.T) {
	tableName := uniqueName("test-cli-streams")
	createStreamTable(t, tableName, ddbtypes.StreamViewTypeKeysOnly)

	golden.New(t, golden.WithIgnoreFields("ResultMetadata", "StreamArn", "StreamLabel", "TableName")).
		Assert(t.Name(), runCLI(t, "dynamodbstreams", "list-streams", "--table-name", tableName))
}

func TestCLI_DynamoDB_DescribeLimits(t *testing.T) {
	out := runCLI(t, "dynamodb", "describe-limits")
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name(), out)
}

func TestCLI_DynamoDB_BackupAndRestore(t *testing.T) {
	sourceName := "test-cli-dynamodb-backup-source"
	targetName := "test-cli-dynamodb-backup-target"

	client := newDynamoDBClient(t)
	createSimpleStringKeyTable(t, client, sourceName)

	t.Cleanup(func() {
		_, _ = client.DeleteTable(context.Background(), &dynamodb.DeleteTableInput{
			TableName: aws.String(targetName),
		})
	})

	opts := golden.WithIgnoreFields(backupDynamicFields...)

	createOut := runCLI(t, "dynamodb", "create-backup",
		"--table-name", sourceName,
		"--backup-name", "cli-backup",
	)
	golden.New(t, opts).Assert(t.Name()+"_create", createOut)

	details, _ := decodeCLIJSON(t, createOut)["BackupDetails"].(map[string]any)

	backupArn, _ := details["BackupArn"].(string)
	if backupArn == "" {
		t.Fatalf("create-backup returned no BackupArn: %s", createOut)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteBackup(context.Background(), &dynamodb.DeleteBackupInput{BackupArn: aws.String(backupArn)})
	})

	golden.New(t, opts).Assert(t.Name()+"_describe",
		runCLI(t, "dynamodb", "describe-backup", "--backup-arn", backupArn))

	golden.New(t, opts).Assert(t.Name()+"_list",
		runCLI(t, "dynamodb", "list-backups", "--table-name", sourceName))

	golden.New(t, opts).Assert(t.Name()+"_restore",
		runCLI(t, "dynamodb", "restore-table-from-backup",
			"--target-table-name", targetName,
			"--backup-arn", backupArn,
		))

	golden.New(t, opts).Assert(t.Name()+"_delete",
		runCLI(t, "dynamodb", "delete-backup", "--backup-arn", backupArn))
}

func TestCLI_DynamoDB_ExportAndImport(t *testing.T) {
	// Exports and imports outlive their table, so names unique to the run keep
	// the ones of earlier runs out of the listings.
	sourceName := uniqueName("test-cli-dynamodb-export-source")
	targetName := uniqueName("test-cli-dynamodb-export-target")
	bucket := "test-cli-dynamodb-export-bucket"

	ddb := newDynamoDBClient(t)
	s3c := newS3Client(t)

	createExportBucket(t, s3c, bucket)
	createSimpleStringKeyTable(t, ddb, sourceName)

	_, err := ddb.PutItem(t.Context(), &dynamodb.PutItemInput{
		TableName: aws.String(sourceName),
		Item:      map[string]ddbtypes.AttributeValue{"pk": &ddbtypes.AttributeValueMemberS{Value: "cli-1"}},
	})
	if err != nil {
		t.Fatalf("failed to put item: %v", err)
	}

	t.Cleanup(func() {
		_, _ = ddb.DeleteTable(context.Background(), &dynamodb.DeleteTableInput{TableName: aws.String(targetName)})
	})

	// The table names and the S3 key prefix, which holds the export ID, change
	// from run to run as well.
	ignored := append(append([]string{"TableName", "S3KeyPrefix"}, exportIgnoredFields...), importIgnoredFields...)
	opts := golden.WithIgnoreFields(ignored...)

	golden.New(t, golden.WithIgnoreFields("ResultMetadata", "EarliestRestorableDateTime", "LatestRestorableDateTime")).
		Assert(t.Name()+"_update_continuous_backups", runCLI(t, "dynamodb", "update-continuous-backups",
			"--table-name", sourceName,
			"--point-in-time-recovery-specification", "PointInTimeRecoveryEnabled=true",
		))

	tableArn := tableARN(t, ddb, sourceName)

	exportOut := runCLI(t, "dynamodb", "export-table-to-point-in-time",
		"--table-arn", tableArn,
		"--s3-bucket", bucket,
		"--s3-prefix", "cli",
	)
	golden.New(t, opts).Assert(t.Name()+"_export", exportOut)

	description, _ := decodeCLIJSON(t, exportOut)["ExportDescription"].(map[string]any)

	exportArn, _ := description["ExportArn"].(string)
	if exportArn == "" {
		t.Fatalf("export-table-to-point-in-time returned no ExportArn: %s", exportOut)
	}

	done := waitForExport(t, ddb, exportArn)
	if done.ExportStatus != ddbtypes.ExportStatusCompleted {
		t.Fatalf("export status = %s, want COMPLETED", done.ExportStatus)
	}

	golden.New(t, opts).Assert(t.Name()+"_describe_export",
		runCLI(t, "dynamodb", "describe-export", "--export-arn", exportArn))

	golden.New(t, opts).Assert(t.Name()+"_list_exports",
		runCLI(t, "dynamodb", "list-exports", "--table-arn", tableArn))

	exportID := exportArn[strings.LastIndex(exportArn, "/")+1:]
	dataPrefix := "cli/AWSDynamoDB/" + exportID + "/data/"

	importOut := runCLI(t, "dynamodb", "import-table",
		"--input-format", "DYNAMODB_JSON",
		"--input-compression-type", "GZIP",
		// The earlier spelling of --s3-bucket-source, which scripts still use.
		"--s-3-bucket-source", "S3Bucket="+bucket+",S3KeyPrefix="+dataPrefix,
		"--table-creation-parameters", `{"TableName":"`+targetName+`","BillingMode":"PAY_PER_REQUEST",`+
			`"KeySchema":[{"AttributeName":"pk","KeyType":"HASH"}],`+
			`"AttributeDefinitions":[{"AttributeName":"pk","AttributeType":"S"}]}`,
	)
	golden.New(t, opts).Assert(t.Name()+"_import", importOut)

	importDescription, _ := decodeCLIJSON(t, importOut)["ImportTableDescription"].(map[string]any)

	importArn, _ := importDescription["ImportArn"].(string)
	if importArn == "" {
		t.Fatalf("import-table returned no ImportArn: %s", importOut)
	}

	if finished := waitForImport(t, ddb, importArn); finished.ImportStatus != ddbtypes.ImportStatusCompleted {
		t.Fatalf("import status = %s, want COMPLETED", finished.ImportStatus)
	}

	describeImportOut := runCLI(t, "dynamodb", "describe-import", "--import-arn", importArn)

	// ProcessedSizeBytes is a gzip size, which depends on the Go version that
	// built the server, so it is checked against the objects instead.
	golden.New(t, golden.WithIgnoreFields(append([]string{"ProcessedSizeBytes"}, ignored...)...)).
		Assert(t.Name()+"_describe_import", describeImportOut)

	var described dynamodb.DescribeImportOutput
	if err := json.Unmarshal(describeImportOut, &described); err != nil {
		t.Fatalf("failed to decode describe-import output: %v", err)
	}

	assertProcessedSize(t, s3c, bucket, dataPrefix, described.ImportTableDescription)

	golden.New(t, opts).Assert(t.Name()+"_list_imports",
		runCLI(t, "dynamodb", "list-imports", "--table-arn", tableARN(t, ddb, targetName)))
}

func TestCLI_EC2_DescribeAvailabilityZones(t *testing.T) {
	out := runCLI(t, "ec2", "describe-availability-zones", "--zone-names", "us-east-1a")
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name(), out)
}

func TestCLI_EC2_DescribeRegions(t *testing.T) {
	out := runCLI(t, "ec2", "describe-regions", "--region-names", "us-east-1")
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name(), out)
}

func TestCLI_EC2_DescribeImages(t *testing.T) {
	out := runCLI(t, "ec2", "describe-images", "--owners", "amazon",
		"--filters", `[{"Name":"name","Values":["al2023-ami-2023.*-arm64"]}]`)
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name(), out)
}

func TestCLI_EC2_DescribeInstanceTypes(t *testing.T) {
	out := runCLI(t, "ec2", "describe-instance-types", "--instance-types", "t3.micro", "--instance-types", "t4g.nano")
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name(), out)
}

func TestCLI_EC2_DescribeInstanceAttribute(t *testing.T) {
	client := newEC2Client(t)

	id := *runLaunchInstance(t, client, &ec2.RunInstancesInput{
		ImageId:                           aws.String("ami-0a1b2c3d4e5f60001"),
		InstanceType:                      types.InstanceTypeT3Micro,
		InstanceInitiatedShutdownBehavior: types.ShutdownBehaviorTerminate,
	}).Instances[0].InstanceId

	out := runCLI(t, "ec2", "describe-instance-attribute", "--instance-id", id,
		"--attribute", "instanceInitiatedShutdownBehavior")
	golden.New(t, golden.WithIgnoreFields("InstanceId", "ResultMetadata")).Assert(t.Name(), out)
}

func TestCLI_EC2_Address(t *testing.T) {
	allocOut := runCLI(t, "ec2", "allocate-address", "--domain", "vpc")
	golden.New(t, golden.WithIgnoreFields("AllocationId", "PublicIp", "ResultMetadata")).Assert(t.Name()+"_allocate", allocOut)

	allocationID, _ := decodeCLIJSON(t, allocOut)["AllocationId"].(string)
	if allocationID == "" {
		t.Fatalf("allocate-address returned no AllocationId: %s", allocOut)
	}

	client := newEC2Client(t)

	t.Cleanup(func() {
		_, _ = client.ReleaseAddress(context.Background(), &ec2.ReleaseAddressInput{AllocationId: aws.String(allocationID)})
	})

	descOut := runCLI(t, "ec2", "describe-addresses", "--allocation-ids", allocationID)
	golden.New(t, golden.WithIgnoreFields("AllocationId", "PublicIp", "ResultMetadata")).Assert(t.Name()+"_describe", descOut)

	runCLI(t, "ec2", "release-address", "--allocation-id", allocationID)

	_, stderr, err := runCLIExpectError(t, "ec2", "describe-addresses", "--allocation-ids", allocationID)
	if err == nil || !strings.Contains(string(stderr), "InvalidAllocationID.NotFound") {
		t.Errorf("describe-addresses after release = %v, stderr %q; want InvalidAllocationID.NotFound", err, stderr)
	}
}

func TestCLI_EC2_RouteTable(t *testing.T) {
	n := newRouteNetwork(t, "10.70.0.0/16", "10.70.1.0/24")
	first := n.createRouteTable(t, n.vpcID)
	second := n.createRouteTable(t, n.vpcID)

	association, err := n.associate(t, first, n.subnetID)
	if err != nil {
		t.Fatal(err)
	}

	replaced := runCLI(t, "ec2", "replace-route-table-association",
		"--association-id", aws.ToString(association.AssociationId), "--route-table-id", second)
	golden.New(t, golden.WithIgnoreFields("NewAssociationId", "ResultMetadata")).Assert(t.Name()+"_replace", replaced)

	associationID, _ := decodeCLIJSON(t, replaced)["NewAssociationId"].(string)
	runCLI(t, "ec2", "disassociate-route-table", "--association-id", associationID)
	runCLI(t, "ec2", "delete-route-table", "--route-table-id", second)

	_, stderr, err := runCLIExpectError(t, "ec2", "delete-route-table", "--route-table-id", second)
	if err == nil || !strings.Contains(string(stderr), "InvalidRouteTableID.NotFound") {
		t.Errorf("delete-route-table twice = %v, stderr %q; want InvalidRouteTableID.NotFound", err, stderr)
	}
}

func TestCLI_EC2_Route(t *testing.T) {
	n := newRouteNetwork(t, "10.79.0.0/16", "10.79.1.0/24")
	table := n.createRouteTable(t, n.vpcID)
	destination := "192.0.2.0/24"
	g := golden.New(t, golden.WithIgnoreFields("ResultMetadata"))

	runCLI(t, "ec2", "create-route", "--route-table-id", table,
		"--destination-cidr-block", destination, "--network-interface-id", "eni-0123456789abcdef0")

	g.Assert(t.Name()+"_replace", runCLI(t, "ec2", "replace-route", "--route-table-id", table,
		"--destination-cidr-block", destination, "--transit-gateway-id", "tgw-0123456789abcdef0"))
	g.Assert(t.Name()+"_replaced", n.describeRouteTable(t, table).Routes)

	g.Assert(t.Name()+"_delete", runCLI(t, "ec2", "delete-route", "--route-table-id", table,
		"--destination-cidr-block", destination))
	g.Assert(t.Name()+"_deleted", n.describeRouteTable(t, table).Routes)
}

func TestCLI_EC2_EgressOnlyInternetGateway(t *testing.T) {
	client := newEC2Client(t)
	vpcID := newTestVpc(t, client, "10.197.0.0/16")
	g := golden.New(t, golden.WithIgnoreFields("EgressOnlyInternetGatewayId", "VpcId", "ClientToken", "ResultMetadata"))

	created := runCLI(t, "ec2", "create-egress-only-internet-gateway", "--vpc-id", vpcID)
	g.Assert(t.Name()+"_create", created)

	gateway, _ := decodeCLIJSON(t, created)["EgressOnlyInternetGateway"].(map[string]any)

	id, _ := gateway["EgressOnlyInternetGatewayId"].(string)
	if id == "" {
		t.Fatalf("create-egress-only-internet-gateway returned no ID: %s", created)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteEgressOnlyInternetGateway(context.Background(),
			&ec2.DeleteEgressOnlyInternetGatewayInput{EgressOnlyInternetGatewayId: aws.String(id)})
	})

	g.Assert(t.Name()+"_describe", runCLI(t, "ec2", "describe-egress-only-internet-gateways",
		"--egress-only-internet-gateway-ids", id))
	g.Assert(t.Name()+"_delete", runCLI(t, "ec2", "delete-egress-only-internet-gateway",
		"--egress-only-internet-gateway-id", id))
}

func TestCLI_EC2_VpcCidrBlockAssociation(t *testing.T) {
	client := newEC2Client(t)
	vpcID := newTestVpc(t, client, "10.172.0.0/16")
	g := golden.New(t, golden.WithIgnoreFields("VpcId", "AssociationId", "ResultMetadata"))

	associated := runCLI(t, "ec2", "associate-vpc-cidr-block", "--vpc-id", vpcID, "--cidr-block", "10.173.0.0/16")
	g.Assert(t.Name()+"_associate", associated)

	association, _ := decodeCLIJSON(t, associated)["CidrBlockAssociation"].(map[string]any)

	id, _ := association["AssociationId"].(string)
	if id == "" {
		t.Fatalf("associate-vpc-cidr-block returned no AssociationId: %s", associated)
	}

	g.Assert(t.Name()+"_disassociate", runCLI(t, "ec2", "disassociate-vpc-cidr-block", "--association-id", id))
}

func TestCLI_EC2_VpcEndpoint(t *testing.T) {
	client := newEC2Client(t)
	vpcID := newTestVpc(t, client, "10.185.0.0/16")

	created := runCLI(t, "ec2", "create-vpc-endpoint", "--vpc-id", vpcID, "--service-name", gatewayEndpointService)

	endpoint, _ := decodeCLIJSON(t, created)["VpcEndpoint"].(map[string]any)

	id, _ := endpoint["VpcEndpointId"].(string)
	if id == "" {
		t.Fatalf("create-vpc-endpoint returned no VpcEndpointId: %s", created)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteVpcEndpoints(context.Background(), &ec2.DeleteVpcEndpointsInput{VpcEndpointIds: []string{id}})
	})

	g := golden.New(t, golden.WithIgnoreFields("VpcEndpointId", "VpcId", "CreationTimestamp", "ResultMetadata"))
	g.Assert(t.Name()+"_create", created)
	g.Assert(t.Name()+"_delete", runCLI(t, "ec2", "delete-vpc-endpoints", "--vpc-endpoint-ids", id))

	_, stderr, err := runCLIExpectError(t, "ec2", "describe-vpc-endpoints", "--vpc-endpoint-ids", id)
	if err == nil || !strings.Contains(string(stderr), "InvalidVpcEndpointId.NotFound") {
		t.Errorf("describe-vpc-endpoints after delete = %v, stderr %q; want InvalidVpcEndpointId.NotFound", err, stderr)
	}
}

func TestCLI_EC2_DescribeVpcEndpointServices(t *testing.T) {
	// Both the service and its region are named, so that the region of the CLI
	// does not show in the output.
	out := runCLI(t, "ec2", "describe-vpc-endpoint-services",
		"--service-names", "com.amazonaws.eu-west-1.ssm", "--service-regions", "eu-west-1")
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name(), out)
}

func TestCLI_EC2_NetworkAcl(t *testing.T) {
	client := newEC2Client(t)
	vpcID := newTestVpc(t, client, "10.158.0.0/16")
	subnetID := mustCreateSubnetIn(t, client, vpcID, "10.158.1.0/24")

	created := runCLI(t, "ec2", "create-network-acl", "--vpc-id", vpcID, "--client-token", "kumo-cli-acl")
	networkAclGolden(t).Assert(t.Name()+"_create", decodeCLIJSON(t, created)["NetworkAcl"])

	acl, _ := decodeCLIJSON(t, created)["NetworkAcl"].(map[string]any)
	aclID, _ := acl["NetworkAclId"].(string)

	t.Cleanup(func() {
		_, _ = client.DeleteNetworkAcl(context.Background(), &ec2.DeleteNetworkAclInput{NetworkAclId: aws.String(aclID)})
	})

	// Inbound rules are named by --ingress, as with the AWS CLI, or by
	// --egress=false.
	entry := []string{
		"--network-acl-id", aclID, "--rule-number", "100",
		"--protocol", "tcp", "--cidr-block", "10.1.0.0/16",
	}
	runCLI(t, append([]string{"ec2", "create-network-acl-entry", "--ingress", "--rule-action", "allow",
		"--port-range", "From=80,To=80"}, entry...)...)
	runCLI(t, append([]string{"ec2", "replace-network-acl-entry", "--egress=false", "--rule-action", "deny",
		"--port-range", "From=443,To=443"}, entry...)...)

	describe := func() []byte {
		return runCLI(t, "ec2", "describe-network-acls", "--network-acl-ids", aclID)
	}
	entries := golden.New(t, golden.WithIgnoreFields("NetworkAclId", "VpcId", "ResultMetadata"))
	entries.Assert(t.Name()+"_describe", describe())

	_, stderr, err := runCLIExpectError(t, "ec2", "delete-network-acl-entry",
		"--network-acl-id", aclID, "--rule-number", "100", "--ingress", "--egress")
	if err == nil || !strings.Contains(string(stderr), "[egress ingress]") {
		t.Errorf("--ingress with --egress = %v, stderr %q; want them refused", err, stderr)
	}

	runCLI(t, "ec2", "delete-network-acl-entry", "--network-acl-id", aclID, "--rule-number", "100", "--ingress")
	entries.Assert(t.Name()+"_entry_deleted", describe())

	association := aws.ToString(subnetAclAssociation(t, client, subnetID).NetworkAclAssociationId)
	replaced := runCLI(t, "ec2", "replace-network-acl-association",
		"--association-id", association, "--network-acl-id", aclID)
	golden.New(t, golden.WithIgnoreFields("NewAssociationId", "ResultMetadata")).Assert(t.Name()+"_replace", replaced)

	associationID, _ := decodeCLIJSON(t, replaced)["NewAssociationId"].(string)
	runCLI(t, "ec2", "replace-network-acl-association", "--association-id", associationID,
		"--network-acl-id", aws.ToString(defaultNetworkAcl(t, client, vpcID).NetworkAclId))
	runCLI(t, "ec2", "delete-network-acl", "--network-acl-id", aclID)

	_, stderr, err = runCLIExpectError(t, "ec2", "delete-network-acl", "--network-acl-id", aclID)
	if err == nil || !strings.Contains(string(stderr), "InvalidNetworkAclID.NotFound") {
		t.Errorf("delete-network-acl twice = %v, stderr %q; want InvalidNetworkAclID.NotFound", err, stderr)
	}
}

func TestCLI_EC2_DescribeSecurityGroupRules(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()

	group, err := client.CreateSecurityGroup(ctx, &ec2.CreateSecurityGroupInput{
		GroupName:   aws.String("kumo-test-cli-sgr"),
		Description: aws.String("kumo-test-cli-sgr"),
	})
	if err != nil {
		t.Fatal(err)
	}

	groupID := aws.ToString(group.GroupId)

	t.Cleanup(func() {
		_, _ = client.DeleteSecurityGroup(context.Background(), &ec2.DeleteSecurityGroupInput{GroupId: aws.String(groupID)})
	})

	// Rules are ordered by their random IDs, so the default egress rule would
	// make the order of the golden unstable.
	revokeDefaultEgress(t, client, groupID)

	if _, err := client.AuthorizeSecurityGroupIngress(ctx, &ec2.AuthorizeSecurityGroupIngressInput{
		GroupId: aws.String(groupID),
		IpPermissions: []ec2types.IpPermission{{
			IpProtocol: aws.String("tcp"),
			FromPort:   aws.Int32(8443),
			ToPort:     aws.Int32(8443),
			IpRanges:   []ec2types.IpRange{{CidrIp: aws.String("10.20.0.0/16"), Description: aws.String("cli rule")}},
		}},
	}); err != nil {
		t.Fatal(err)
	}

	out := runCLI(t, "ec2", "describe-security-group-rules",
		"--filters", `[{"Name":"group-id","Values":["`+groupID+`"]}]`)
	golden.New(t, golden.WithIgnoreFields("SecurityGroupRuleId", "SecurityGroupRuleArn", "GroupId", "ResultMetadata")).Assert(t.Name(), out)
}

func TestCLI_Events_CreateBusAndPutEvents(t *testing.T) {
	busName := "test-cli-events-bus"

	createOut := runCLI(t, "events", "create-event-bus", "--name", busName)
	golden.New(t, golden.WithIgnoreFields("EventBusArn", "ResultMetadata")).Assert(t.Name()+"_create", createOut)

	client := newEventBridgeClient(t)
	t.Cleanup(func() {
		_, _ = client.DeleteEventBus(context.Background(), &eventbridge.DeleteEventBusInput{
			Name: aws.String(busName),
		})
	})

	entries := `[{"Source":"cli.test","DetailType":"cli-event","Detail":"{\"key\":\"value\"}","EventBusName":"` + busName + `"}]`

	putOut := runCLI(t, "events", "put-events", "--entries", entries)
	golden.New(t, golden.WithIgnoreFields("EventId", "ResultMetadata")).Assert(t.Name()+"_put", putOut)
}

func TestCLI_ACM_RequestAndDescribeCertificate(t *testing.T) {
	domainName := "cli-test.example.com"

	requestOut := runCLI(t, "acm", "request-certificate", "--domain-name", domainName)
	requested := decodeCLIJSON(t, requestOut)
	golden.New(t, golden.WithIgnoreFields("CertificateArn", "ResultMetadata")).Assert(t.Name()+"_request", requestOut)

	arn, _ := requested["CertificateArn"].(string)
	if arn == "" {
		t.Fatalf("request-certificate: no CertificateArn in output: %s", requestOut)
	}

	client := newACMClient(t)
	t.Cleanup(func() {
		_, _ = client.DeleteCertificate(context.Background(), &acm.DeleteCertificateInput{
			CertificateArn: aws.String(arn),
		})
	})

	describeOut := runCLI(t, "acm", "describe-certificate", "--certificate-arn", arn)
	golden.New(t, golden.WithIgnoreFields(
		"CertificateArn", "CreatedAt", "IssuedAt", "NotBefore", "NotAfter", "Serial", "ResultMetadata",
	)).Assert(t.Name()+"_describe", describeOut)
}

func TestCLI_ACM_TagLifecycle(t *testing.T) {
	requestOut := runCLI(t, "acm", "request-certificate", "--domain-name", "cli-tags.example.com")
	requested := decodeCLIJSON(t, requestOut)

	arn, _ := requested["CertificateArn"].(string)
	if arn == "" {
		t.Fatalf("request-certificate: no CertificateArn in output: %s", requestOut)
	}

	client := newACMClient(t)
	t.Cleanup(func() {
		_, _ = client.DeleteCertificate(context.Background(), &acm.DeleteCertificateInput{
			CertificateArn: aws.String(arn),
		})
	})

	runCLI(t, "acm", "add-tags-to-certificate", "--certificate-arn", arn,
		"--tags", "Key=env,Value=prod", "--tags", "Key=team,Value=web")

	listOut := runCLI(t, "acm", "list-tags-for-certificate", "--certificate-arn", arn)
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_list", listOut)

	runCLI(t, "acm", "remove-tags-from-certificate", "--certificate-arn", arn, "--tags", "Key=team")

	listAfterOut := runCLI(t, "acm", "list-tags-for-certificate", "--certificate-arn", arn)
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_list_after_remove", listAfterOut)
}

func TestCLI_SecretsManager_TagVersionAndRestoreLifecycle(t *testing.T) {
	name := "test-cli-secretsmanager"

	createOut := runCLI(t, "secretsmanager", "create-secret", "--name", name, "--secret-string", "one")
	created := decodeCLIJSON(t, createOut)

	smCleanup(t, newSecretsManagerClient(t), name)

	firstVersion, _ := created["VersionId"].(string)
	if firstVersion == "" {
		t.Fatalf("create-secret: no VersionId in output: %s", createOut)
	}

	runCLI(t, "secretsmanager", "tag-resource", "--secret-id", name, "--tags", "Key=env,Value=prod", "--tags", "Key=team,Value=web")
	runCLI(t, "secretsmanager", "untag-resource", "--secret-id", name, "--tag-keys", "team")

	describeOut := runCLI(t, "secretsmanager", "describe-secret", "--secret-id", name)
	golden.New(t, golden.WithIgnoreFields(
		"ARN", "CreatedDate", "LastChangedDate", "VersionIdsToStages", "ResultMetadata",
	)).Assert(t.Name()+"_describe", describeOut)

	secondOut := runCLI(t, "secretsmanager", "put-secret-value", "--secret-id", name, "--secret-string", "two")
	secondVersion, _ := decodeCLIJSON(t, secondOut)["VersionId"].(string)

	// Roll AWSCURRENT back to the first version.
	runCLI(t, "secretsmanager", "update-secret-version-stage", "--secret-id", name,
		"--version-stage", "AWSCURRENT", "--move-to-version-id", firstVersion, "--remove-from-version-id", secondVersion)

	versionsOut := runCLI(t, "secretsmanager", "list-secret-version-ids", "--secret-id", name)
	golden.New(t, golden.WithIgnoreFields(
		"ARN", "CreatedDate", "VersionId", "LastAccessedDate", "ResultMetadata",
	)).Assert(t.Name()+"_versions", versionsOut)

	batchOut := runCLI(t, "secretsmanager", "batch-get-secret-value", "--secret-id-list", name)
	golden.New(t, golden.WithIgnoreFields(
		"ARN", "CreatedDate", "VersionId", "ResultMetadata",
	)).Assert(t.Name()+"_batch_get", batchOut)

	runCLI(t, "secretsmanager", "delete-secret", "--secret-id", name, "--recovery-window-in-days", "7")

	restoreOut := runCLI(t, "secretsmanager", "restore-secret", "--secret-id", name)
	golden.New(t, golden.WithIgnoreFields("ARN", "ResultMetadata")).Assert(t.Name()+"_restore", restoreOut)

	getOut := runCLI(t, "secretsmanager", "get-secret-value", "--secret-id", name)
	golden.New(t, golden.WithIgnoreFields(
		"ARN", "CreatedDate", "VersionId", "ResultMetadata",
	)).Assert(t.Name()+"_get", getOut)
}

func TestCLI_SecretsManager_Replication(t *testing.T) {
	name := "test-cli-secretsmanager-replication"

	runCLI(t, "secretsmanager", "create-secret", "--name", name, "--secret-string", "one")

	client := newSecretsManagerClient(t)
	smCleanup(t, client, name)
	smReplicaCleanup(t, client, name, "eu-west-1", "ap-northeast-1")

	replicateOut := runCLI(t, "secretsmanager", "replicate-secret-to-regions", "--secret-id", name,
		"--add-replica-regions", "Region=eu-west-1",
		"--add-replica-regions", "Region=ap-northeast-1,KmsKeyId=alias/replica")
	golden.New(t, golden.WithIgnoreFields("ARN", "ResultMetadata")).Assert(t.Name()+"_replicate", replicateOut)

	removeOut := runCLI(t, "secretsmanager", "remove-regions-from-replication", "--secret-id", name,
		"--remove-replica-regions", "eu-west-1")
	golden.New(t, golden.WithIgnoreFields("ARN", "ResultMetadata")).Assert(t.Name()+"_remove", removeOut)
}

func TestCLI_Lambda_FunctionLifecycle(t *testing.T) {
	functionName := "test-cli-lambda-function"
	code := `{"ZipFile":"` + base64.StdEncoding.EncodeToString([]byte("fake-zip-content")) + `"}`

	createOut := runCLI(t, "lambda", "create-function",
		"--function-name", functionName,
		"--runtime", "python3.12",
		"--role", "arn:aws:iam::000000000000:role/test-role",
		"--handler", "index.handler",
		"--code", code,
	)
	golden.New(t, golden.WithIgnoreFields(
		"FunctionArn", "CodeSha256", "LastModified", "RevisionId",
	)).Assert(t.Name()+"_create", createOut)

	client := newLambdaClient(t)
	t.Cleanup(func() {
		_, _ = client.DeleteFunction(context.Background(), &lambda.DeleteFunctionInput{
			FunctionName: aws.String(functionName),
		})
	})

	listOut := runCLI(t, "lambda", "list-functions")
	list := decodeCLIJSON(t, listOut)

	functions, _ := list["Functions"].([]any)

	found := false

	for _, f := range functions {
		fn, ok := f.(map[string]any)
		if ok && fn["FunctionName"] == functionName {
			found = true

			break
		}
	}

	if !found {
		t.Errorf("function %s not found in list-functions output: %s", functionName, listOut)
	}

	getOut := runCLI(t, "lambda", "get-function", "--function-name", functionName)
	golden.New(t, golden.WithIgnoreFields(
		"FunctionArn", "CodeSha256", "LastModified", "Location", "RevisionId",
	)).Assert(t.Name()+"_get", getOut)

	runCLI(t, "lambda", "delete-function", "--function-name", functionName)

	if _, stderr, err := runCLIExpectError(t, "lambda", "get-function", "--function-name", functionName); err == nil {
		t.Fatalf("expected get-function to fail after delete-function, stderr:\n%s", stderr)
	}
}

// TestCLI_Lambda_InvokeWithEndpoint exercises the local-dev loop the
// InvokeEndpoint extension exists for: create-function with a kumo-only
// --invoke-endpoint pointing at a local HTTP server, then invoke round-trips
// the payload through it, mirroring TestLambda_InvokeWithEndpoint in
// lambda_test.go.
func TestCLI_Lambda_InvokeWithEndpoint(t *testing.T) {
	mockServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]any
		_ = json.NewDecoder(r.Body).Decode(&payload)

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"statusCode": 200,
			"echoed":     payload,
		})
	}))
	t.Cleanup(mockServer.Close)

	functionName := "test-cli-lambda-invoke-endpoint"
	code := `{"ZipFile":"` + base64.StdEncoding.EncodeToString([]byte("fake-zip-content")) + `"}`

	runCLI(t, "lambda", "create-function",
		"--function-name", functionName,
		"--runtime", "python3.12",
		"--role", "arn:aws:iam::000000000000:role/test-role",
		"--handler", "index.handler",
		"--code", code,
		"--invoke-endpoint", mockServer.URL,
	)

	client := newLambdaClient(t)
	t.Cleanup(func() {
		_, _ = client.DeleteFunction(context.Background(), &lambda.DeleteFunctionInput{
			FunctionName: aws.String(functionName),
		})
	})

	outfile := filepath.Join(t.TempDir(), "invoke-out.json")

	metadataOut := runCLI(t, "lambda", "invoke",
		"--function-name", functionName,
		"--payload", `{"key":"value"}`,
		outfile,
	)

	metadata := decodeCLIJSON(t, metadataOut)
	if statusCode, _ := metadata["StatusCode"].(float64); statusCode != http.StatusOK {
		t.Errorf("unexpected StatusCode in invoke output: %v (full output: %s)", metadata["StatusCode"], metadataOut)
	}

	payloadBytes, err := os.ReadFile(outfile)
	if err != nil {
		t.Fatalf("read invoke outfile: %v", err)
	}

	var payload map[string]any
	if err := json.Unmarshal(payloadBytes, &payload); err != nil {
		t.Fatalf("decode invoke outfile: %v\ncontents: %s", err, payloadBytes)
	}

	echoed, _ := payload["echoed"].(map[string]any)
	if echoed["key"] != "value" {
		t.Errorf("payload did not round-trip through InvokeEndpoint: %s", payloadBytes)
	}
}

func TestCLI_SESv2_IdentityAndSendEmail(t *testing.T) {
	emailIdentity := "cli-sender@example.com"

	createOut := runCLI(t, "sesv2", "create-email-identity", "--email-identity", emailIdentity)
	golden.New(t, golden.WithIgnoreFields("Tokens", "ResultMetadata")).Assert(t.Name()+"_create", createOut)

	client := newSESv2Client(t)
	t.Cleanup(func() {
		_, _ = client.DeleteEmailIdentity(context.Background(), &sesv2.DeleteEmailIdentityInput{
			EmailIdentity: aws.String(emailIdentity),
		})
	})

	sendOut := runCLI(t, "sesv2", "send-email",
		"--from-email-address", emailIdentity,
		"--destination", `{"ToAddresses":["recipient@example.com"]}`,
		"--content", `{"Simple":{"Subject":{"Data":"CLI Test Subject"},"Body":{"Text":{"Data":"CLI test body"}}}}`,
	)
	golden.New(t, golden.WithIgnoreFields("MessageId", "ResultMetadata")).Assert(t.Name()+"_send", sendOut)
}

func TestCLI_Route53_HostedZoneAndRecordLifecycle(t *testing.T) {
	zoneName := "cli-test.example.com"

	createOut := runCLI(t, "route53", "create-hosted-zone",
		"--name", zoneName,
		"--caller-reference", "test-cli-route53-create-hosted-zone",
	)
	created := decodeCLIJSON(t, createOut)
	golden.New(t, golden.WithIgnoreFields(
		"Id", "SubmittedAt", "NameServers", "Location", "ResultMetadata",
	)).Assert(t.Name()+"_create", createOut)

	hostedZone, _ := created["HostedZone"].(map[string]any)

	zoneID, _ := hostedZone["Id"].(string)
	if zoneID == "" {
		t.Fatalf("create-hosted-zone: no HostedZone.Id in output: %s", createOut)
	}

	client := newRoute53Client(t)
	t.Cleanup(func() {
		_, _ = client.ChangeResourceRecordSets(context.Background(), &route53.ChangeResourceRecordSetsInput{
			HostedZoneId: aws.String(zoneID),
			ChangeBatch: &route53Types.ChangeBatch{
				Changes: []route53Types.Change{
					{
						Action: route53Types.ChangeActionDelete,
						ResourceRecordSet: &route53Types.ResourceRecordSet{
							Name: aws.String("www.cli-test.example.com."),
							Type: route53Types.RRTypeA,
							TTL:  aws.Int64(300),
							ResourceRecords: []route53Types.ResourceRecord{
								{Value: aws.String("192.0.2.1")},
							},
						},
					},
				},
			},
		})
		_, _ = client.DeleteHostedZone(context.Background(), &route53.DeleteHostedZoneInput{
			Id: aws.String(zoneID),
		})
	})

	getOut := runCLI(t, "route53", "get-hosted-zone", "--id", zoneID)
	golden.New(t, golden.WithIgnoreFields(
		"Id", "ResourceRecordSetCount", "NameServers", "ResultMetadata",
	)).Assert(t.Name()+"_get", getOut)

	commentOut := runCLI(t, "route53", "update-hosted-zone-comment", "--id", zoneID, "--comment", "updated by the CLI")
	golden.New(t, golden.WithIgnoreFields("Id", "ResultMetadata")).Assert(t.Name()+"_update_comment", commentOut)

	recordChangeBatch := `{"Changes":[{"Action":"CREATE","ResourceRecordSet":` +
		`{"Name":"www.cli-test.example.com.","Type":"A","TTL":300,"ResourceRecords":[{"Value":"192.0.2.1"}]}}]}`

	changeOut := runCLI(t, "route53", "change-resource-record-sets",
		"--hosted-zone-id", zoneID, "--change-batch", recordChangeBatch)
	golden.New(t, golden.WithIgnoreFields("Id", "SubmittedAt", "ResultMetadata")).Assert(t.Name()+"_change", changeOut)

	listOut := runCLI(t, "route53", "list-resource-record-sets", "--hosted-zone-id", zoneID)
	if !recordSetInList(t, listOut, "www.cli-test.example.com.", "A") {
		t.Errorf("record set should be in list-resource-record-sets output: %s", listOut)
	}
}

// recordSetInList reports whether a resource record set with the given name
// and type is present in a list-resource-record-sets CLI JSON output.
func recordSetInList(t *testing.T, listOut []byte, name, recordType string) bool {
	t.Helper()

	list := decodeCLIJSON(t, listOut)

	recordSets, _ := list["ResourceRecordSets"].([]any)

	for _, rs := range recordSets {
		record, ok := rs.(map[string]any)
		if !ok {
			continue
		}

		if record["Name"] == name && record["Type"] == recordType {
			return true
		}
	}

	return false
}

func TestCLI_CloudFront_DistributionCreateAndGet(t *testing.T) {
	distributionConfig := `{` +
		`"CallerReference":"test-cli-cloudfront-create-distribution",` +
		`"Origins":{"Quantity":1,"Items":[{"Id":"myS3Origin","DomainName":"mybucket.s3.amazonaws.com",` +
		`"S3OriginConfig":{"OriginAccessIdentity":""}}]},` +
		`"DefaultCacheBehavior":{"TargetOriginId":"myS3Origin","ViewerProtocolPolicy":"allow-all",` +
		`"CachePolicyId":"658327ea-f89d-4fab-a63d-7e88639e58f6"},` +
		`"Comment":"CLI test distribution",` +
		`"Enabled":true}`

	createOut := runCLI(t, "cloudfront", "create-distribution", "--distribution-config", distributionConfig)
	created := decodeCLIJSON(t, createOut)
	golden.New(t, golden.WithIgnoreFields(
		"Id", "ARN", "DomainName", "LastModifiedTime", "ETag", "Location", "ResultMetadata",
	)).Assert(t.Name()+"_create", createOut)

	distribution, _ := created["Distribution"].(map[string]any)

	distID, _ := distribution["Id"].(string)
	if distID == "" {
		t.Fatalf("create-distribution: no Distribution.Id in output: %s", createOut)
	}

	etag, _ := created["ETag"].(string)
	if etag == "" {
		t.Fatalf("create-distribution: no ETag in output: %s", createOut)
	}

	client := newCloudFrontClient(t)
	t.Cleanup(func() {
		_, _ = client.DeleteDistribution(context.Background(), &cloudfront.DeleteDistributionInput{
			Id:      aws.String(distID),
			IfMatch: aws.String(etag),
		})
	})

	getOut := runCLI(t, "cloudfront", "get-distribution", "--id", distID)
	golden.New(t, golden.WithIgnoreFields(
		"Id", "ARN", "DomainName", "LastModifiedTime", "ETag", "Location", "ResultMetadata",
	)).Assert(t.Name()+"_get", getOut)
}

func TestCLI_IAM_GroupAndPolicyVersionLifecycle(t *testing.T) {
	const (
		userName   = "test-cli-iam-user"
		groupName  = "test-cli-iam-group"
		policyName = "test-cli-iam-policy"
	)

	ignore := golden.WithIgnoreFields("GroupId", "UserId", "PolicyId", "CreateDate", "UpdateDate", "ResultMetadata")
	client := newIAMClient(t)

	runCLI(t, "iam", "create-user", "--user-name", userName)
	t.Cleanup(func() {
		_, _ = client.DeleteUser(context.Background(), &iam.DeleteUserInput{UserName: aws.String(userName)})
	})

	createOut := runCLI(t, "iam", "create-group", "--group-name", groupName)
	golden.New(t, ignore).Assert(t.Name()+"_create_group", createOut)
	t.Cleanup(func() {
		_, _ = client.RemoveUserFromGroup(context.Background(), &iam.RemoveUserFromGroupInput{
			GroupName: aws.String(groupName), UserName: aws.String(userName),
		})
		_, _ = client.DeleteGroup(context.Background(), &iam.DeleteGroupInput{GroupName: aws.String(groupName)})
	})

	runCLI(t, "iam", "add-user-to-group", "--group-name", groupName, "--user-name", userName)

	getOut := runCLI(t, "iam", "get-group", "--group-name", groupName)
	golden.New(t, ignore).Assert(t.Name()+"_get_group", getOut)

	forUserOut := runCLI(t, "iam", "list-groups-for-user", "--user-name", userName)
	golden.New(t, ignore).Assert(t.Name()+"_list_groups_for_user", forUserOut)

	document := `{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Action":"s3:GetObject","Resource":"*"}]}`

	policyOut := runCLI(t, "iam", "create-policy", "--policy-name", policyName, "--policy-document", document)

	policy, _ := decodeCLIJSON(t, policyOut)["Policy"].(map[string]any)

	policyArn, _ := policy["Arn"].(string)
	if policyArn == "" {
		t.Fatalf("create-policy: no Policy.Arn in output: %s", policyOut)
	}

	t.Cleanup(func() {
		ctx := context.Background()
		_, _ = client.DeletePolicyVersion(ctx, &iam.DeletePolicyVersionInput{PolicyArn: aws.String(policyArn), VersionId: aws.String("v1")})
		_, _ = client.DeletePolicy(ctx, &iam.DeletePolicyInput{PolicyArn: aws.String(policyArn)})
	})

	versionOut := runCLI(t, "iam", "create-policy-version", "--policy-arn", policyArn, "--policy-document", document, "--set-as-default")
	golden.New(t, ignore).Assert(t.Name()+"_create_policy_version", versionOut)

	listOut := runCLI(t, "iam", "list-policy-versions", "--policy-arn", policyArn)
	golden.New(t, ignore).Assert(t.Name()+"_list_policy_versions", listOut)
}

func TestCLI_IAM_UserPolicyTagAndLoginProfile(t *testing.T) {
	const userName = "test-cli-iam-user-policy"

	ignore := golden.WithIgnoreFields("UserId", "CreateDate", "ResultMetadata")
	client := newIAMClient(t)

	runCLI(t, "iam", "create-user", "--user-name", userName)
	t.Cleanup(func() { deleteIAMUserCompletely(client, userName) })

	runCLI(t, "iam", "put-user-policy", "--user-name", userName, "--policy-name", "inline", "--policy-document", iamS3ReadPolicy)

	getOut := runCLI(t, "iam", "get-user-policy", "--user-name", userName, "--policy-name", "inline")
	golden.New(t, ignore).Assert(t.Name()+"_get_user_policy", getOut)

	listOut := runCLI(t, "iam", "list-user-policies", "--user-name", userName)
	golden.New(t, ignore).Assert(t.Name()+"_list_user_policies", listOut)

	runCLI(t, "iam", "tag-user", "--user-name", userName, "--tags", "Key=Environment,Value=test", "--tags", "Key=Owner,Value=team-a")
	runCLI(t, "iam", "untag-user", "--user-name", userName, "--tag-keys", "Owner")

	tagsOut := runCLI(t, "iam", "list-user-tags", "--user-name", userName)
	golden.New(t, ignore).Assert(t.Name()+"_list_user_tags", tagsOut)

	runCLI(t, "iam", "create-login-profile", "--user-name", userName, "--password", iamStrongPassword)

	profileOut := runCLI(t, "iam", "get-login-profile", "--user-name", userName)
	golden.New(t, ignore).Assert(t.Name()+"_get_login_profile", profileOut)

	runCLI(t, "iam", "update-user", "--user-name", userName, "--new-path", "/test-cli-iam/")

	userOut := runCLI(t, "iam", "get-user", "--user-name", userName)
	golden.New(t, ignore).Assert(t.Name()+"_get_user", userOut)
}

func TestCLI_SNS_MobilePushLifecycle(t *testing.T) {
	ignore := golden.WithIgnoreFields("PlatformApplicationArn", "EndpointArn", "ResultMetadata")

	createAppOut := runCLI(t, "sns", "create-platform-application", "--name", "test-cli-sns-push", "--platform", "GCM",
		"--attributes", `{"PlatformCredential":"cli-secret-api-key"}`)
	golden.New(t, ignore).Assert(t.Name()+"_create_application", createAppOut)

	appARN, _ := decodeCLIJSON(t, createAppOut)["PlatformApplicationArn"].(string)
	if appARN == "" {
		t.Fatalf("create-platform-application: no PlatformApplicationArn in output: %s", createAppOut)
	}

	client := newSNSClient(t)
	t.Cleanup(func() {
		_, _ = client.DeletePlatformApplication(context.Background(), &sns.DeletePlatformApplicationInput{PlatformApplicationArn: aws.String(appARN)})
	})

	runCLI(t, "sns", "set-platform-application-attributes", "--platform-application-arn", appARN,
		"--attributes", `{"SuccessFeedbackSampleRate":"25"}`)

	getAppOut := runCLI(t, "sns", "get-platform-application-attributes", "--platform-application-arn", appARN)
	golden.New(t, ignore).Assert(t.Name()+"_get_application_attributes", getAppOut)

	listAppsOut := runCLI(t, "sns", "list-platform-applications")
	if !strings.Contains(string(listAppsOut), appARN) {
		t.Errorf("list-platform-applications does not list %s: %s", appARN, listAppsOut)
	}

	createEndpointOut := runCLI(t, "sns", "create-platform-endpoint", "--platform-application-arn", appARN,
		"--token", "cli-device-token", "--custom-user-data", "cli-user")
	golden.New(t, ignore).Assert(t.Name()+"_create_endpoint", createEndpointOut)

	endpointARN, _ := decodeCLIJSON(t, createEndpointOut)["EndpointArn"].(string)
	if endpointARN == "" {
		t.Fatalf("create-platform-endpoint: no EndpointArn in output: %s", createEndpointOut)
	}

	runCLI(t, "sns", "set-endpoint-attributes", "--endpoint-arn", endpointARN, "--attributes", `{"Enabled":"false"}`)

	getEndpointOut := runCLI(t, "sns", "get-endpoint-attributes", "--endpoint-arn", endpointARN)
	golden.New(t, ignore).Assert(t.Name()+"_get_endpoint_attributes", getEndpointOut)

	listEndpointsOut := runCLI(t, "sns", "list-endpoints-by-platform-application", "--platform-application-arn", appARN)
	golden.New(t, ignore).Assert(t.Name()+"_list_endpoints", listEndpointsOut)

	runCLI(t, "sns", "delete-endpoint", "--endpoint-arn", endpointARN)
	runCLI(t, "sns", "delete-platform-application", "--platform-application-arn", appARN)
}

func TestCLI_SNS_PhoneNumberOptOut(t *testing.T) {
	ignore := golden.WithIgnoreFields("ResultMetadata")

	checkOut := runCLI(t, "sns", "check-if-phone-number-is-opted-out", "--phone-number", "+15555550101")
	golden.New(t, ignore).Assert(t.Name()+"_check", checkOut)

	listOut := runCLI(t, "sns", "list-phone-numbers-opted-out")
	golden.New(t, ignore).Assert(t.Name()+"_list", listOut)

	// OptInPhoneNumber has no output to print; the command must just succeed.
	runCLI(t, "sns", "opt-in-phone-number", "--phone-number", "+15555550101")
}

func TestCLI_ACMPCA_RootCertificateAuthority(t *testing.T) {
	ignore := golden.WithIgnoreFields(
		"CertificateAuthorityArn", "CertificateArn", "Arn", "CreatedAt", "LastStateChangeAt",
		"NotBefore", "NotAfter", "Serial", "Certificate", "CertificateChain", "Csr", "ResultMetadata",
	)

	createOut := runCLI(t, "acm-pca", "create-certificate-authority",
		"--certificate-authority-type", "ROOT",
		"--certificate-authority-configuration",
		`{"KeyAlgorithm":"EC_prime256v1","SigningAlgorithm":"SHA256WITHECDSA","Subject":{"CommonName":"kumo cli root"}}`)
	golden.New(t, ignore).Assert(t.Name()+"_create", createOut)

	arn, _ := decodeCLIJSON(t, createOut)["CertificateAuthorityArn"].(string)
	if arn == "" {
		t.Fatalf("create-certificate-authority: no CertificateAuthorityArn in output: %s", createOut)
	}

	t.Cleanup(func() {
		client := newACMPCAClient(t)
		ctx := context.Background()
		_, _ = client.UpdateCertificateAuthority(ctx, &acmpca.UpdateCertificateAuthorityInput{
			CertificateAuthorityArn: aws.String(arn),
			Status:                  "DISABLED",
		})
		_, _ = client.DeleteCertificateAuthority(ctx, &acmpca.DeleteCertificateAuthorityInput{
			CertificateAuthorityArn: aws.String(arn),
		})
	})

	csrOut := runCLI(t, "acm-pca", "get-certificate-authority-csr", "--certificate-authority-arn", arn)
	csr, _ := decodeCLIJSON(t, csrOut)["Csr"].(string)

	issueOut := runCLI(t, "acm-pca", "issue-certificate", "--certificate-authority-arn", arn,
		"--csr", base64.StdEncoding.EncodeToString([]byte(csr)),
		"--signing-algorithm", "SHA256WITHECDSA",
		"--template-arn", "arn:aws:acm-pca:::template/RootCACertificate/V1",
		"--validity", "Type=DAYS,Value=30")
	certificateARN, _ := decodeCLIJSON(t, issueOut)["CertificateArn"].(string)

	getOut := runCLI(t, "acm-pca", "get-certificate",
		"--certificate-authority-arn", arn, "--certificate-arn", certificateARN)
	golden.New(t, ignore).Assert(t.Name()+"_get_certificate", getOut)

	certificate, _ := decodeCLIJSON(t, getOut)["Certificate"].(string)

	runCLI(t, "acm-pca", "import-certificate-authority-certificate", "--certificate-authority-arn", arn,
		"--certificate", base64.StdEncoding.EncodeToString([]byte(certificate)))

	describeOut := runCLI(t, "acm-pca", "describe-certificate-authority", "--certificate-authority-arn", arn)
	golden.New(t, ignore).Assert(t.Name()+"_describe", describeOut)
}

func TestCLI_Budgets_Lifecycle(t *testing.T) {
	const (
		name = "test-cli-budget"
		// The budget starts on a fixed date so that the output does not
		// depend on the current one.
		budget       = `{"BudgetName":"test-cli-budget","BudgetType":"COST","TimeUnit":"MONTHLY","BudgetLimit":{"Amount":"100","Unit":"USD"},"TimePeriod":{"Start":"2024-01-01T00:00:00Z"}}`
		notification = `{"NotificationType":"ACTUAL","ComparisonOperator":"GREATER_THAN","Threshold":80,"ThresholdType":"PERCENTAGE"}`
	)

	run := func(command string, args ...string) []byte {
		base := []string{"budgets", command, "--account-id", budgetsAccountID, "--budget-name", name}

		return runCLI(t, append(base, args...)...)
	}

	runCLI(t, "budgets", "create-budget", "--account-id", budgetsAccountID, "--budget", budget)
	t.Cleanup(func() { deleteTestBudget(newBudgetsClient(t), name) })

	run("create-notification", "--notification", notification,
		"--subscribers", "SubscriptionType=EMAIL,Address=ops@example.com")

	golden.New(t, golden.WithIgnoreFields("LastUpdatedTime", "ResultMetadata")).
		Assert(t.Name()+"_describe", run("describe-budget"))

	// The filter expression is shown unless the flag is explicitly false.
	const filtered = "test-cli-budget-filtered"

	runCLI(t, "budgets", "create-budget", "--account-id", budgetsAccountID, "--budget",
		`{"BudgetName":"`+filtered+`","BudgetType":"COST","TimeUnit":"MONTHLY","BudgetLimit":{"Amount":"1","Unit":"USD"},`+
			`"FilterExpression":{"Dimensions":{"Key":"REGION","Values":["us-east-1"]}},"Metrics":["UnblendedCost"]}`)
	t.Cleanup(func() { deleteTestBudget(newBudgetsClient(t), filtered) })

	for command, args := range map[string][]string{
		"describe-budget":  {"--budget-name", filtered},
		"describe-budgets": nil,
	} {
		base := append([]string{"budgets", command, "--account-id", budgetsAccountID}, args...)

		if out := runCLI(t, base...); !bytes.Contains(out, []byte("us-east-1")) {
			t.Errorf("%s hides the filter expression by default: %s", command, out)
		}

		if out := runCLI(t, append(base, "--show-filter-expression=false")...); bytes.Contains(out, []byte("us-east-1")) {
			t.Errorf("%s --show-filter-expression=false still shows the filter expression: %s", command, out)
		}
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).
		Assert(t.Name()+"_notifications", run("describe-notifications-for-budget"))
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).
		Assert(t.Name()+"_subscribers", run("describe-subscribers-for-notification", "--notification", notification))

	createdOut := run("create-budget-action",
		"--notification-type", "ACTUAL",
		"--action-type", "APPLY_IAM_POLICY",
		"--action-threshold", `{"ActionThresholdType":"PERCENTAGE","ActionThresholdValue":90}`,
		"--approval-model", "MANUAL",
		"--execution-role-arn", budgetsRoleArn,
		"--definition", `{"IamActionDefinition":{"PolicyArn":"`+budgetsPolicyArn+`","Roles":["test-cli-budget-role"]}}`,
		"--subscribers", "SubscriptionType=EMAIL,Address=ops@example.com",
	)

	actionID, _ := decodeCLIJSON(t, createdOut)["ActionId"].(string)
	if actionID == "" {
		t.Fatalf("create-budget-action: no ActionId in output: %s", createdOut)
	}

	golden.New(t, golden.WithIgnoreFields("ActionId", "ResultMetadata")).
		Assert(t.Name()+"_action", run("describe-budget-action", "--action-id", actionID))

	run("delete-budget-action", "--action-id", actionID)
	run("delete-budget")

	if _, stderr, err := runCLIExpectError(t, "budgets", "describe-budget", "--account-id", budgetsAccountID, "--budget-name", name); err == nil {
		t.Errorf("describe-budget of a deleted budget succeeded, stderr: %s", stderr)
	}
}

// assertCLIGolden runs the CLI and records what it prints. It is not a closure,
// whose generated name would end up in the golden file name.
func assertCLIGolden(t *testing.T, options []golden.Option, name string, args ...string) {
	t.Helper()

	golden.New(t, options...).Assert(t.Name()+"_"+name, runCLI(t, args...))
}

func TestCLI_RAM_ResourceShare(t *testing.T) {
	// Lists are compared in order. The catalog of permissions is the same on
	// every run, so its goldens compare all of it.
	ignore := []golden.Option{golden.WithIgnoreOrder(false), golden.WithIgnoreFields(
		"ResourceShareArn", "CreationTime", "LastUpdatedTime", "ClientToken", "NextToken", "ResultMetadata",
	)}
	catalog := []golden.Option{golden.WithIgnoreOrder(false), golden.WithIgnoreFields("ResultMetadata")}
	attached := []golden.Option{
		golden.WithIgnoreOrder(false), golden.WithIgnoreFields("LastUpdatedTime", "ResultMetadata"),
	}

	createOut := runCLI(t, "ram", "create-resource-share",
		"--name", "test-cli-ram",
		"--resource-arns", ramSubnetARN,
		"--principals", ramExternalAccount,
		"--tags", "key=env,value=test",
		"--resource-share-configuration", "retainSharingOnAccountLeaveOrganization=true",
	)
	golden.New(t, ignore...).Assert(t.Name()+"_create", createOut)

	// A false value of the flag has to reach the server as false.
	closedOut := runCLI(t, "ram", "create-resource-share",
		"--name", "test-cli-ram-closed", "--allow-external-principals=false")
	golden.New(t, ignore...).Assert(t.Name()+"_closed", closedOut)

	closed, _ := decodeCLIJSON(t, closedOut)["ResourceShare"].(map[string]any)
	closedARN, _ := closed["ResourceShareArn"].(string)

	assertCLIGolden(t, ignore, "opened",
		"ram", "update-resource-share", "--resource-share-arn", closedARN, "--no-allow-external-principals=false")
	runCLI(t, "ram", "delete-resource-share", "--resource-share-arn", closedARN)

	share, _ := decodeCLIJSON(t, createOut)["ResourceShare"].(map[string]any)

	arn, _ := share["ResourceShareArn"].(string)
	if arn == "" {
		t.Fatalf("create-resource-share: no ResourceShareArn in output: %s", createOut)
	}

	client := newRAMClient(t)
	t.Cleanup(func() {
		_, _ = client.DeleteResourceShare(context.Background(), &ram.DeleteResourceShareInput{
			ResourceShareArn: aws.String(arn),
		})
	})

	assertCLIGolden(t, ignore, "associate",
		"ram", "associate-resource-share", "--resource-share-arn", arn, "--resource-arns", ramParameterARN)
	assertCLIGolden(t, ignore, "associations",
		"ram", "get-resource-share-associations", "--association-type", "RESOURCE", "--resource-share-arns", arn)
	assertCLIGolden(t, ignore, "resources",
		"ram", "list-resources", "--resource-owner", "SELF", "--resource-share-arns", arn,
		"--resource-type", "ssm:Parameter")
	assertCLIGolden(t, ignore, "principals",
		"ram", "list-principals", "--resource-owner", "SELF", "--resource-share-arns", arn)

	runCLI(t, "ram", "tag-resource", "--resource-share-arn", arn, "--tags", "key=team,value=a")
	runCLI(t, "ram", "untag-resource", "--resource-share-arn", arn, "--tag-keys", "env")
	assertCLIGolden(t, ignore, "tagged",
		"ram", "get-resource-shares", "--resource-owner", "SELF", "--resource-share-arns", arn,
		"--tag-filters", `[{"tagKey":"team","tagValues":["a"]}]`)

	assertCLIGolden(t, ignore, "replace_permission",
		"ram", "associate-resource-share-permission", "--resource-share-arn", arn,
		"--permission-arn", ramParameterHistory, "--replace")
	assertCLIGolden(t, attached, "permissions",
		"ram", "list-resource-share-permissions", "--resource-share-arn", arn)
	assertCLIGolden(t, catalog, "available",
		"ram", "list-permissions", "--resource-type", "ssm:Parameter", "--permission-status", "ATTACHABLE")
	assertCLIGolden(t, catalog, "owned", "ram", "list-permissions", "--resource-owner", "SELF")
	assertCLIGolden(t, catalog, "permission", "ram", "get-permission", "--permission-arn", ramParameterHistory)

	assertCLIGolden(t, ignore, "disassociate",
		"ram", "disassociate-resource-share", "--resource-share-arn", arn, "--resource-arns", ramParameterARN)
	assertCLIGolden(t, ignore, "remove_permission",
		"ram", "disassociate-resource-share-permission", "--resource-share-arn", arn,
		"--permission-arn", ramParameterHistory)
	assertCLIGolden(t, ignore, "update",
		"ram", "update-resource-share", "--resource-share-arn", arn, "--name", "test-cli-ram-renamed")
	assertCLIGolden(t, ignore, "delete", "ram", "delete-resource-share", "--resource-share-arn", arn)
}
