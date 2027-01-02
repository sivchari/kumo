//go:build integration

package integration

import (
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/firehose"
	"github.com/aws/aws-sdk-go-v2/service/firehose/types"
)

func TestCLI_Firehose_Encryption(t *testing.T) {
	t.Parallel()

	client := createFirehoseClient(t)
	name := "cli-fh-encryption"

	createDeliveryStream(t, client, &firehose.CreateDeliveryStreamInput{
		DeliveryStreamName:                 aws.String(name),
		ExtendedS3DestinationConfiguration: firehoseS3(),
	})

	runCLI(t, "firehose", "start-delivery-stream-encryption", "--delivery-stream-name", name,
		"--delivery-stream-encryption-configuration-input",
		"KeyType=CUSTOMER_MANAGED_CMK,KeyARN=arn:aws:kms:us-east-1:000000000000:key/cli")

	encryption := describeDeliveryStream(t, client, name).DeliveryStreamEncryptionConfiguration
	if encryption.KeyType != types.KeyTypeCustomerManagedCmk ||
		aws.ToString(encryption.KeyARN) != "arn:aws:kms:us-east-1:000000000000:key/cli" {
		t.Fatalf("encryption = %s with %q, want the customer key", encryption.KeyType, aws.ToString(encryption.KeyARN))
	}

	runCLI(t, "firehose", "stop-delivery-stream-encryption", "--delivery-stream-name", name)

	status := describeDeliveryStream(t, client, name).DeliveryStreamEncryptionConfiguration.Status
	if status != types.DeliveryStreamEncryptionStatusDisabled {
		t.Fatalf("status = %s, want %s", status, types.DeliveryStreamEncryptionStatusDisabled)
	}
}
