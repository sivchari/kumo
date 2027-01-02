//go:build integration

package integration

import (
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/firehose"
	"github.com/aws/aws-sdk-go-v2/service/firehose/types"
	"github.com/sivchari/golden"
)

// firehoseBackup is the S3 destination behind a destination that is not S3.
func firehoseBackup() *types.S3DestinationConfiguration {
	return &types.S3DestinationConfiguration{
		BucketARN: aws.String("arn:aws:s3:::fh-backup"),
		RoleARN:   aws.String(firehoseRoleARN),
		Prefix:    aws.String("failed/"),
	}
}

func firehoseSecret() *types.SecretsManagerConfiguration {
	return &types.SecretsManagerConfiguration{
		Enabled:   aws.Bool(true),
		SecretARN: aws.String("arn:aws:secretsmanager:us-east-1:000000000000:secret:fh"),
		RoleARN:   aws.String(firehoseRoleARN),
	}
}

func firehoseVPC() *types.VpcConfiguration {
	return &types.VpcConfiguration{
		RoleARN:          aws.String(firehoseRoleARN),
		SubnetIds:        []string{"subnet-1"},
		SecurityGroupIds: []string{"sg-1"},
	}
}

// Every destination is described with what it was created with, secrets aside.
func TestFirehose_Destinations(t *testing.T) {
	t.Parallel()

	client := createFirehoseClient(t)
	destinations := map[string]*firehose.CreateDeliveryStreamInput{
		"http": {HttpEndpointDestinationConfiguration: &types.HttpEndpointDestinationConfiguration{
			EndpointConfiguration: &types.HttpEndpointConfiguration{
				Url:       aws.String("http://localhost:1/ingest"),
				Name:      aws.String("ingest"),
				AccessKey: aws.String("not-to-be-described"),
			},
			S3Configuration: firehoseBackup(),
			RoleARN:         aws.String(firehoseRoleARN),
			RequestConfiguration: &types.HttpEndpointRequestConfiguration{
				ContentEncoding:  types.ContentEncodingGzip,
				CommonAttributes: []types.HttpEndpointCommonAttribute{{AttributeName: aws.String("env"), AttributeValue: aws.String("test")}},
			},
			RetryOptions: &types.HttpEndpointRetryOptions{DurationInSeconds: aws.Int32(30)},
			S3BackupMode: types.HttpEndpointS3BackupModeAllData,
		}},
		"redshift": {RedshiftDestinationConfiguration: &types.RedshiftDestinationConfiguration{
			ClusterJDBCURL:        aws.String("jdbc:redshift://localhost:5439/dev"),
			CopyCommand:           &types.CopyCommand{DataTableName: aws.String("events"), CopyOptions: aws.String("json 'auto'")},
			RoleARN:               aws.String(firehoseRoleARN),
			Username:              aws.String("fh"),
			Password:              aws.String("not-to-be-described"),
			S3Configuration:       firehoseBackup(),
			S3BackupMode:          types.RedshiftS3BackupModeEnabled,
			S3BackupConfiguration: firehoseBackup(),
		}},
		"elasticsearch": {ElasticsearchDestinationConfiguration: &types.ElasticsearchDestinationConfiguration{
			DomainARN:       aws.String("arn:aws:es:us-east-1:000000000000:domain/fh"),
			IndexName:       aws.String("events"),
			TypeName:        aws.String("event"),
			RoleARN:         aws.String(firehoseRoleARN),
			S3Configuration: firehoseBackup(),
		}},
		"opensearch": {AmazonopensearchserviceDestinationConfiguration: &types.AmazonopensearchserviceDestinationConfiguration{
			ClusterEndpoint: aws.String("http://localhost:1"),
			IndexName:       aws.String("events"),
			RoleARN:         aws.String(firehoseRoleARN),
			S3Configuration: firehoseBackup(),
			VpcConfiguration: &types.VpcConfiguration{
				RoleARN:          aws.String(firehoseRoleARN),
				SubnetIds:        []string{"subnet-1"},
				SecurityGroupIds: []string{"sg-1"},
			},
		}},
		"serverless": {AmazonOpenSearchServerlessDestinationConfiguration: &types.AmazonOpenSearchServerlessDestinationConfiguration{
			CollectionEndpoint: aws.String("http://localhost:1"),
			IndexName:          aws.String("events"),
			RoleARN:            aws.String(firehoseRoleARN),
			S3Configuration:    firehoseBackup(),
			VpcConfiguration:   firehoseVPC(),
		}},
		"splunk": {SplunkDestinationConfiguration: &types.SplunkDestinationConfiguration{
			HECEndpoint:                       aws.String("http://localhost:1"),
			HECEndpointType:                   types.HECEndpointTypeRaw,
			HECToken:                          aws.String("token"),
			HECAcknowledgmentTimeoutInSeconds: aws.Int32(180),
			S3Configuration:                   firehoseBackup(),
		}},
		"snowflake": {SnowflakeDestinationConfiguration: &types.SnowflakeDestinationConfiguration{
			AccountUrl:      aws.String("https://account.snowflakecomputing.com"),
			Database:        aws.String("db"),
			Schema:          aws.String("public"),
			Table:           aws.String("events"),
			User:            aws.String("fh"),
			PrivateKey:      aws.String("not-to-be-described"),
			KeyPassphrase:   aws.String("not-to-be-described"),
			RoleARN:         aws.String(firehoseRoleARN),
			S3Configuration: firehoseBackup(),
		}},
		"iceberg": {IcebergDestinationConfiguration: &types.IcebergDestinationConfiguration{
			CatalogConfiguration: &types.CatalogConfiguration{CatalogARN: aws.String("arn:aws:glue:us-east-1:000000000000:catalog")},
			RoleARN:              aws.String(firehoseRoleARN),
			S3Configuration:      firehoseBackup(),
			AppendOnly:           aws.Bool(true),
			DestinationTableConfigurationList: []types.DestinationTableConfiguration{{
				DestinationDatabaseName: aws.String("db"),
				DestinationTableName:    aws.String("events"),
				UniqueKeys:              []string{"id"},
			}},
		}},
	}

	// No subtests: the golden file is named after the function that asserts.
	for destination, input := range destinations {
		name := "fh-destination-" + destination
		input.DeliveryStreamName = aws.String(name)
		createDeliveryStream(t, client, input)
		assertDeliveryStream(t, destination, describeDeliveryStream(t, client, name))
	}
}

// An update of the same destination keeps what it leaves out, also inside the
// S3 destination behind it.
func TestFirehose_UpdateHTTPEndpointDestination(t *testing.T) {
	t.Parallel()

	client := createFirehoseClient(t)
	name := "fh-update-http"

	createDeliveryStream(t, client, &firehose.CreateDeliveryStreamInput{
		DeliveryStreamName:                 aws.String(name),
		ExtendedS3DestinationConfiguration: firehoseS3(),
	})

	// Nothing of the destination that is replaced is left.
	updateDeliveryStream(t, client, name, &firehose.UpdateDestinationInput{
		HttpEndpointDestinationUpdate: &types.HttpEndpointDestinationUpdate{
			EndpointConfiguration: &types.HttpEndpointConfiguration{
				Url:  aws.String("http://localhost:1/ingest"),
				Name: aws.String("ingest"),
			},
			S3Update: &types.S3DestinationUpdate{
				BucketARN: aws.String("arn:aws:s3:::fh-backup"),
				RoleARN:   aws.String(firehoseRoleARN),
				Prefix:    aws.String("failed/"),
			},
			RetryOptions: &types.HttpEndpointRetryOptions{DurationInSeconds: aws.Int32(30)},
		},
	})
	assertDeliveryStream(t, "replaced", describeDeliveryStream(t, client, name))

	updateDeliveryStream(t, client, name, &firehose.UpdateDestinationInput{
		HttpEndpointDestinationUpdate: &types.HttpEndpointDestinationUpdate{
			EndpointConfiguration: &types.HttpEndpointConfiguration{Url: aws.String("http://localhost:1/v2")},
			S3Update:              &types.S3DestinationUpdate{ErrorOutputPrefix: aws.String("errors/")},
		},
	})
	assertDeliveryStream(t, "merged", describeDeliveryStream(t, client, name))
}

// Every source is described with what it was created with.
func TestFirehose_Sources(t *testing.T) {
	t.Parallel()

	client := createFirehoseClient(t)
	sources := map[string]*firehose.CreateDeliveryStreamInput{
		"direct": {DirectPutSourceConfiguration: &types.DirectPutSourceConfiguration{ThroughputHintInMBs: aws.Int32(5)}},
		"kinesis": {
			DeliveryStreamType: types.DeliveryStreamTypeKinesisStreamAsSource,
			KinesisStreamSourceConfiguration: &types.KinesisStreamSourceConfiguration{
				KinesisStreamARN: aws.String("arn:aws:kinesis:us-east-1:000000000000:stream/fh-source"),
				RoleARN:          aws.String(firehoseRoleARN),
			},
		},
		"msk": {
			DeliveryStreamType: types.DeliveryStreamTypeMSKAsSource,
			MSKSourceConfiguration: &types.MSKSourceConfiguration{
				MSKClusterARN: aws.String("arn:aws:kafka:us-east-1:000000000000:cluster/fh/1"),
				TopicName:     aws.String("events"),
				AuthenticationConfiguration: &types.AuthenticationConfiguration{
					RoleARN:      aws.String(firehoseRoleARN),
					Connectivity: types.ConnectivityPrivate,
				},
				ReadFromTimestamp: aws.Time(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)),
			},
		},
		"database": {
			DeliveryStreamType: types.DeliveryStreamTypeDatabaseAsSource,
			DatabaseSourceConfiguration: &types.DatabaseSourceConfiguration{
				Type:                   types.DatabaseTypeMySQL,
				Endpoint:               aws.String("localhost"),
				Port:                   aws.Int32(3306),
				Databases:              &types.DatabaseList{Include: []string{"db"}},
				Tables:                 &types.DatabaseTableList{Include: []string{"db.events"}},
				SnapshotWatermarkTable: aws.String("db.watermark"),
				DatabaseSourceAuthenticationConfiguration: &types.DatabaseSourceAuthenticationConfiguration{
					SecretsManagerConfiguration: firehoseSecret(),
				},
				DatabaseSourceVPCConfiguration: &types.DatabaseSourceVPCConfiguration{
					VpcEndpointServiceName: aws.String("com.amazonaws.vpce.us-east-1.vpce-svc-1"),
				},
			},
		},
	}

	for source, input := range sources {
		name := "fh-source-" + source
		input.DeliveryStreamName = aws.String(name)
		input.ExtendedS3DestinationConfiguration = firehoseS3()
		createDeliveryStream(t, client, input)
		assertDeliveryStream(t, source, describeDeliveryStream(t, client, name))
	}
}

func TestFirehose_Encryption(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	client := createFirehoseClient(t)
	name := aws.String("fh-encryption")
	sourced := aws.String("fh-encryption-sourced")
	key := aws.String("arn:aws:kms:us-east-1:000000000000:key/first")

	createDeliveryStream(t, client, &firehose.CreateDeliveryStreamInput{
		DeliveryStreamName:                 name,
		ExtendedS3DestinationConfiguration: firehoseS3(),
		DeliveryStreamEncryptionConfigurationInput: &types.DeliveryStreamEncryptionConfigurationInput{
			KeyType: types.KeyTypeCustomerManagedCmk,
			KeyARN:  key,
		},
	})
	createDeliveryStream(t, client, &firehose.CreateDeliveryStreamInput{
		DeliveryStreamName:                 sourced,
		DeliveryStreamType:                 types.DeliveryStreamTypeKinesisStreamAsSource,
		ExtendedS3DestinationConfiguration: firehoseS3(),
		KinesisStreamSourceConfiguration: &types.KinesisStreamSourceConfiguration{
			KinesisStreamARN: aws.String("arn:aws:kinesis:us-east-1:000000000000:stream/fh-source"),
			RoleARN:          aws.String(firehoseRoleARN),
		},
	})

	// encrypted reports whether both puts say that they encrypted.
	encrypted := func() [2]bool {
		one, err := client.PutRecord(ctx, &firehose.PutRecordInput{
			DeliveryStreamName: name,
			Record:             &types.Record{Data: []byte("record")},
		})
		if err != nil {
			t.Fatal(err)
		}

		many, err := client.PutRecordBatch(ctx, &firehose.PutRecordBatchInput{
			DeliveryStreamName: name,
			Records:            []types.Record{{Data: []byte("record")}},
		})
		if err != nil {
			t.Fatal(err)
		}

		return [2]bool{aws.ToBool(one.Encrypted), aws.ToBool(many.Encrypted)}
	}
	start := func(stream *string, keyType types.KeyType, arn *string) error {
		input := &firehose.StartDeliveryStreamEncryptionInput{DeliveryStreamName: stream}
		if keyType != "" {
			input.DeliveryStreamEncryptionConfigurationInput = &types.DeliveryStreamEncryptionConfigurationInput{
				KeyType: keyType,
				KeyARN:  arn,
			}
		}

		_, err := client.StartDeliveryStreamEncryption(ctx, input)

		return err
	}
	stop := func(stream *string) error {
		_, err := client.StopDeliveryStreamEncryption(ctx, &firehose.StopDeliveryStreamEncryptionInput{
			DeliveryStreamName: stream,
		})

		return err
	}
	assertDeliveryStream(t, "created", describeDeliveryStream(t, client, *name))

	if got := encrypted(); got != [2]bool{true, true} {
		t.Fatalf("puts to an encrypted stream say %v", got)
	}

	if err := stop(name); err != nil {
		t.Fatal(err)
	}

	assertDeliveryStream(t, "stopped", describeDeliveryStream(t, client, *name))

	if got := encrypted(); got != [2]bool{} {
		t.Fatalf("puts to a stream that is not encrypted say %v", got)
	}

	// Without a configuration the key is AWS's own.
	if err := start(name, "", nil); err != nil {
		t.Fatal(err)
	}

	assertDeliveryStream(t, "started", describeDeliveryStream(t, client, *name))

	if err := start(name, types.KeyTypeCustomerManagedCmk, key); err != nil {
		t.Fatal(err)
	}

	assertDeliveryStream(t, "rekeyed", describeDeliveryStream(t, client, *name))

	refused := map[string]error{
		"start without a key":             start(name, types.KeyTypeCustomerManagedCmk, nil),
		"start with a key that is unused": start(name, types.KeyTypeAwsOwnedCmk, key),
		"start on a missing stream":       start(aws.String("fh-encryption-missing"), "", nil),
		"stop on a missing stream":        stop(aws.String("fh-encryption-missing")),
		"start on a stream with a source": start(sourced, "", nil),
		"create with a source and encryption": func() error {
			_, err := client.CreateDeliveryStream(ctx, &firehose.CreateDeliveryStreamInput{
				DeliveryStreamName:                 aws.String("fh-encryption-bad"),
				DeliveryStreamType:                 types.DeliveryStreamTypeKinesisStreamAsSource,
				ExtendedS3DestinationConfiguration: firehoseS3(),
				KinesisStreamSourceConfiguration: &types.KinesisStreamSourceConfiguration{
					KinesisStreamARN: aws.String("arn:aws:kinesis:us-east-1:000000000000:stream/fh-source"),
					RoleARN:          aws.String(firehoseRoleARN),
				},
				DeliveryStreamEncryptionConfigurationInput: &types.DeliveryStreamEncryptionConfigurationInput{
					KeyType: types.KeyTypeAwsOwnedCmk,
				},
			})

			return err
		}(),
	}

	refusals := make(map[string]firehoseRefusal, len(refused))
	for what, err := range refused {
		refusals[what] = firehoseRefusalOf(t, what, err)
	}

	golden.New(t).Assert(t.Name()+"_refusals", refusals)
}
