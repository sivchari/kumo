{
  "DeliveryStreamARN": "arn:aws:firehose:us-east-1:000000000000:deliverystream/fh-encryption",
  "DeliveryStreamName": "fh-encryption",
  "DeliveryStreamStatus": "ACTIVE",
  "DeliveryStreamType": "DirectPut",
  "Destinations": [
    {
      "DestinationId": "ac99c647-1ad0-4fa6-8d3d-2a10f629ee25",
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
    "KeyARN": "arn:aws:kms:us-east-1:000000000000:key/first",
    "KeyType": "CUSTOMER_MANAGED_CMK",
    "Status": "ENABLED"
  },
  "FailureDescription": null,
  "LastUpdateTimestamp": "2027-01-02T15:19:05.53Z",
  "Source": null
}