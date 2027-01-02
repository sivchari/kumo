//go:build integration

package integration

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	ddbtypes "github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/aws/aws-sdk-go-v2/service/kinesis"
	kinesistypes "github.com/aws/aws-sdk-go-v2/service/kinesis/types"
	"github.com/aws/aws-sdk-go-v2/service/kms"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
)

// rawBinary is the option AWS examples add to give a binary value as text.
var rawBinary = []string{"--cli-binary-format", "raw-in-base64-out"}

func runCLIRaw(t *testing.T, args ...string) []byte {
	t.Helper()

	return runCLI(t, append(args, rawBinary...)...)
}

// With raw-in-base64-out the server must get the text itself, wherever a
// command takes a binary value: each case is read by another part of the CLI.
func TestCLI_BinaryFormatRaw(t *testing.T) {
	t.Run("generated flag", testCLIRawFlag)
	t.Run("generated JSON", testCLIRawJSON)
	t.Run("generated key=value", testCLIRawKeyValue)
	t.Run("DynamoDB JSON", testCLIRawDynamoDB)
	t.Run("lambda code", testCLIRawLambdaCode)
	t.Run("sesv2 content", testCLIRawEmail)
}

func testCLIRawFlag(t *testing.T) {
	client := newKMSClient(t)
	keyID := createKMSTestKey(t, client, &kms.CreateKeyInput{Description: aws.String("CLI raw plaintext")})

	// "text" is also valid base64, which the default would decode.
	encrypted := decodeCLIJSON(t, runCLIRaw(t, "kms", "encrypt", "--key-id", keyID, "--plaintext", "text"))

	blob, _ := encrypted["CiphertextBlob"].(string)

	ciphertext, err := base64.StdEncoding.DecodeString(blob)
	if err != nil {
		t.Fatalf("decode CiphertextBlob: %v", err)
	}

	out, err := client.Decrypt(t.Context(), &kms.DecryptInput{CiphertextBlob: ciphertext})
	if err != nil {
		t.Fatal(err)
	}

	if string(out.Plaintext) != "text" {
		t.Errorf("plaintext = %q, want %q", out.Plaintext, "text")
	}
}

// A binary value inside a JSON flag follows the option too, and stays base64
// without it.
func testCLIRawJSON(t *testing.T) {
	client := newSQSClient(t)

	queue, err := client.CreateQueue(t.Context(), &sqs.CreateQueueInput{QueueName: aws.String(uniqueName("cli-binary"))})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteQueue(context.Background(), &sqs.DeleteQueueInput{QueueUrl: queue.QueueUrl})
	})

	send := func(value string, options ...string) {
		runCLI(t, append([]string{
			"sqs", "send-message", "--queue-url", aws.ToString(queue.QueueUrl), "--message-body", "m",
			"--message-attributes", `{"k":{"DataType":"Binary","BinaryValue":"` + value + `"}}`,
		}, options...)...)
	}
	send("raw attribute", rawBinary...)
	send(base64.StdEncoding.EncodeToString([]byte("encoded attribute")))

	out, err := client.ReceiveMessage(t.Context(), &sqs.ReceiveMessageInput{
		QueueUrl: queue.QueueUrl, MaxNumberOfMessages: 10, MessageAttributeNames: []string{"All"},
	})
	if err != nil {
		t.Fatal(err)
	}

	got := map[string]bool{}
	for _, message := range out.Messages {
		got[string(message.MessageAttributes["k"].BinaryValue)] = true
	}

	if len(got) != 2 || !got["raw attribute"] || !got["encoded attribute"] {
		t.Errorf("binary attributes = %v", got)
	}
}

func testCLIRawKeyValue(t *testing.T) {
	client := newKinesisClient(t)
	stream := uniqueName("cli-binary")

	if _, err := client.CreateStream(t.Context(), &kinesis.CreateStreamInput{StreamName: aws.String(stream), ShardCount: aws.Int32(1)}); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteStream(context.Background(), &kinesis.DeleteStreamInput{StreamName: aws.String(stream)})
	})

	runCLIRaw(t, "kinesis", "put-records", "--stream-name", stream, "--records", "Data=raw record,PartitionKey=k")

	shards, err := client.ListShards(t.Context(), &kinesis.ListShardsInput{StreamName: aws.String(stream)})
	if err != nil {
		t.Fatal(err)
	}

	iterator, err := client.GetShardIterator(t.Context(), &kinesis.GetShardIteratorInput{
		StreamName: aws.String(stream), ShardId: shards.Shards[0].ShardId,
		ShardIteratorType: kinesistypes.ShardIteratorTypeTrimHorizon,
	})
	if err != nil {
		t.Fatal(err)
	}

	out, err := client.GetRecords(t.Context(), &kinesis.GetRecordsInput{ShardIterator: iterator.ShardIterator})
	if err != nil {
		t.Fatal(err)
	}

	if len(out.Records) != 1 || string(out.Records[0].Data) != "raw record" {
		t.Errorf("records = %v", out.Records)
	}
}

func testCLIRawDynamoDB(t *testing.T) {
	client := newDynamoDBClient(t)
	table := uniqueName("cli-binary")

	_, err := client.CreateTable(t.Context(), &dynamodb.CreateTableInput{
		TableName:            aws.String(table),
		KeySchema:            []ddbtypes.KeySchemaElement{{AttributeName: aws.String("pk"), KeyType: ddbtypes.KeyTypeHash}},
		AttributeDefinitions: []ddbtypes.AttributeDefinition{{AttributeName: aws.String("pk"), AttributeType: ddbtypes.ScalarAttributeTypeS}},
		BillingMode:          ddbtypes.BillingModePayPerRequest,
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteTable(context.Background(), &dynamodb.DeleteTableInput{TableName: aws.String(table)})
	})

	runCLIRaw(t, "dynamodb", "put-item", "--table-name", table, "--item", `{"pk":{"S":"a"},"b":{"B":"raw item"}}`)

	out, err := client.GetItem(t.Context(), &dynamodb.GetItemInput{
		TableName: aws.String(table), Key: map[string]ddbtypes.AttributeValue{"pk": &ddbtypes.AttributeValueMemberS{Value: "a"}},
	})
	if err != nil {
		t.Fatal(err)
	}

	if value, ok := out.Item["b"].(*ddbtypes.AttributeValueMemberB); !ok || string(value.Value) != "raw item" {
		t.Errorf("item = %v", out.Item)
	}
}

func testCLIRawLambdaCode(t *testing.T) {
	name := uniqueName("cli-binary")

	runCLIRaw(t, "lambda", "create-function", "--function-name", name, "--runtime", "python3.12",
		"--role", "arn:aws:iam::000000000000:role/test-role", "--handler", "index.handler",
		"--code", `{"ZipFile":"raw code"}`)
	t.Cleanup(func() { _, _, _ = runCLIExpectError(t, "lambda", "delete-function", "--function-name", name) })

	function := decodeCLIJSON(t, runCLI(t, "lambda", "get-function", "--function-name", name))
	configuration, _ := function["Configuration"].(map[string]any)

	sum := sha256.Sum256([]byte("raw code"))
	if want := base64.StdEncoding.EncodeToString(sum[:]); configuration["CodeSha256"] != want {
		t.Errorf("CodeSha256 = %v, want %s", configuration["CodeSha256"], want)
	}
}

func testCLIRawEmail(t *testing.T) {
	from := uniqueName("cli-binary") + "@example.com"

	runCLIRaw(t, "sesv2", "send-email", "--from-email-address", from,
		"--destination", `{"ToAddresses":["to@example.com"]}`,
		"--content", `{"Raw":{"Data":"Subject: raw"}}`)

	resp, err := http.Get(testEndpoint() + "/kumo/ses/v2/sent-emails")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	var sent struct {
		SentEmails []struct {
			FromEmailAddress string
			RawData          []byte
		}
	}
	if err := json.NewDecoder(resp.Body).Decode(&sent); err != nil {
		t.Fatal(err)
	}

	for _, email := range sent.SentEmails {
		if email.FromEmailAddress == from {
			if string(email.RawData) != "Subject: raw" {
				t.Errorf("raw message = %q", email.RawData)
			}

			return
		}
	}

	t.Errorf("no email from %s was sent", from)
}

// A value of the option that AWS CLI v2 does not have, and a file reference,
// which kumo does not read, must fail instead of sending something else.
func TestCLI_BinaryFormatRefusals(t *testing.T) {
	for _, tt := range []struct {
		name string
		args []string
		want string
	}{
		{"unknown format", []string{"kms", "list-keys", "--cli-binary-format", "raw"}, "raw-in-base64-out"},
		{"file reference", append([]string{"lambda", "invoke", "--function-name", "f", "--payload", "file://event.json", "out.json"}, rawBinary...), "does not read file://"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, stderr, err := runCLIExpectError(t, tt.args...)
			if err == nil || !strings.Contains(string(stderr), tt.want) {
				t.Errorf("kumo %s: err = %v, stderr:\n%s", strings.Join(tt.args, " "), err, stderr)
			}
		})
	}
}
