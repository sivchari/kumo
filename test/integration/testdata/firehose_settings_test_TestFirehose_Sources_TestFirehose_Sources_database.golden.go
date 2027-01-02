{
  "DeliveryStreamARN": "arn:aws:firehose:us-east-1:000000000000:deliverystream/fh-source-database",
  "DeliveryStreamName": "fh-source-database",
  "DeliveryStreamStatus": "ACTIVE",
  "DeliveryStreamType": "DatabaseAsSource",
  "Destinations": [
    {
      "DestinationId": "2fff525b-4a94-4f5d-ac7c-411f981e60e5",
      "AmazonOpenSearchServerlessDestinationDescription": null,
      "AmazonopensearchserviceDestinationDescription": null,
      "ElasticsearchDestinationDescription": null,
      "ExtendedS3DestinationDescription": {
        "BucketARN": "arn:aws:s3:::fh-bucket",
        "BufferingHints": {
          "IntervalInSeconds": 300,
          "SizeInMBs": 5
        },
        "CompressionFormat": "UNCOMPRESSED",
        "EncryptionConfiguration": {
          "KMSEncryptionConfig": null,
          "NoEncryptionConfig": "NoEncryption"
        },
        "RoleARN": "arn:aws:iam::000000000000:role/firehose",
        "CloudWatchLoggingOptions": null,
        "CustomTimeZone": "UTC",
        "DataFormatConversionConfiguration": null,
        "DynamicPartitioningConfiguration": null,
        "ErrorOutputPrefix": null,
        "FileExtension": null,
        "Prefix": null,
        "ProcessingConfiguration": null,
        "S3BackupDescription": null,
        "S3BackupMode": "Disabled"
      },
      "HttpEndpointDestinationDescription": null,
      "IcebergDestinationDescription": null,
      "RedshiftDestinationDescription": null,
      "S3DestinationDescription": {
        "BucketARN": "arn:aws:s3:::fh-bucket",
        "BufferingHints": {
          "IntervalInSeconds": 300,
          "SizeInMBs": 5
        },
        "CompressionFormat": "UNCOMPRESSED",
        "EncryptionConfiguration": {
          "KMSEncryptionConfig": null,
          "NoEncryptionConfig": "NoEncryption"
        },
        "RoleARN": "arn:aws:iam::000000000000:role/firehose",
        "CloudWatchLoggingOptions": null,
        "ErrorOutputPrefix": null,
        "Prefix": null
      },
      "SnowflakeDestinationDescription": null,
      "SplunkDestinationDescription": null
    }
  ],
  "HasMoreDestinations": false,
  "VersionId": "1",
  "CreateTimestamp": "2027-01-02T15:19:05.535Z",
  "DeliveryStreamEncryptionConfiguration": {
    "FailureDescription": null,
    "KeyARN": null,
    "KeyType": "",
    "Status": "DISABLED"
  },
  "FailureDescription": null,
  "LastUpdateTimestamp": "2027-01-02T15:19:05.535Z",
  "Source": {
    "DatabaseSourceDescription": {
      "Columns": null,
      "DatabaseSourceAuthenticationConfiguration": {
        "SecretsManagerConfiguration": {
          "Enabled": true,
          "RoleARN": "arn:aws:iam::000000000000:role/firehose",
          "SecretARN": "arn:aws:secretsmanager:us-east-1:000000000000:secret:fh"
        }
      },
      "DatabaseSourceVPCConfiguration": {
        "VpcEndpointServiceName": "com.amazonaws.vpce.us-east-1.vpce-svc-1"
      },
      "Databases": {
        "Exclude": null,
        "Include": [
          "db"
        ]
      },
      "Endpoint": "localhost",
      "Port": 3306,
      "SSLMode": "",
      "SnapshotInfo": null,
      "SnapshotWatermarkTable": "db.watermark",
      "SurrogateKeys": null,
      "Tables": {
        "Exclude": null,
        "Include": [
          "db.events"
        ]
      },
      "Type": "MySQL"
    },
    "DirectPutSourceDescription": null,
    "KinesisStreamSourceDescription": null,
    "MSKSourceDescription": null
  }
}