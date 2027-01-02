{
  "DeliveryStreamARN": "arn:aws:firehose:us-east-1:000000000000:deliverystream/fh-source-msk",
  "DeliveryStreamName": "fh-source-msk",
  "DeliveryStreamStatus": "ACTIVE",
  "DeliveryStreamType": "MSKAsSource",
  "Destinations": [
    {
      "DestinationId": "7188e368-3258-4563-8c89-ea4fb8329f32",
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
  "CreateTimestamp": "2027-01-02T15:19:05.53Z",
  "DeliveryStreamEncryptionConfiguration": {
    "FailureDescription": null,
    "KeyARN": null,
    "KeyType": "",
    "Status": "DISABLED"
  },
  "FailureDescription": null,
  "LastUpdateTimestamp": "2027-01-02T15:19:05.53Z",
  "Source": {
    "DatabaseSourceDescription": null,
    "DirectPutSourceDescription": null,
    "KinesisStreamSourceDescription": null,
    "MSKSourceDescription": {
      "AuthenticationConfiguration": {
        "Connectivity": "PRIVATE",
        "RoleARN": "arn:aws:iam::000000000000:role/firehose"
      },
      "DeliveryStartTimestamp": "2027-01-02T15:19:05.53Z",
      "MSKClusterARN": "arn:aws:kafka:us-east-1:000000000000:cluster/fh/1",
      "ReadFromTimestamp": "2026-01-02T03:04:05Z",
      "TopicName": "events"
    }
  }
}