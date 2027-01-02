{
  "DeliveryStreamARN": "arn:aws:firehose:us-east-1:000000000000:deliverystream/fh-s3-destination",
  "DeliveryStreamName": "fh-s3-destination",
  "DeliveryStreamStatus": "ACTIVE",
  "DeliveryStreamType": "DirectPut",
  "Destinations": [
    {
      "DestinationId": "eba9149b-3dfb-4564-909c-1625d11a6010",
      "AmazonOpenSearchServerlessDestinationDescription": null,
      "AmazonopensearchserviceDestinationDescription": null,
      "ElasticsearchDestinationDescription": null,
      "ExtendedS3DestinationDescription": {
        "BucketARN": "arn:aws:s3:::fh-second",
        "BufferingHints": {
          "IntervalInSeconds": 60,
          "SizeInMBs": 1
        },
        "CompressionFormat": "ZIP",
        "EncryptionConfiguration": {
          "KMSEncryptionConfig": null,
          "NoEncryptionConfig": "NoEncryption"
        },
        "RoleARN": "arn:aws:iam::000000000000:role/firehose-v2",
        "CloudWatchLoggingOptions": {
          "Enabled": true,
          "LogGroupName": "second",
          "LogStreamName": "second-delivery"
        },
        "CustomTimeZone": "UTC",
        "DataFormatConversionConfiguration": null,
        "DynamicPartitioningConfiguration": null,
        "ErrorOutputPrefix": "errors/v2/",
        "FileExtension": ".log",
        "Prefix": "data/v2/",
        "ProcessingConfiguration": null,
        "S3BackupDescription": null,
        "S3BackupMode": "Disabled"
      },
      "HttpEndpointDestinationDescription": null,
      "IcebergDestinationDescription": null,
      "RedshiftDestinationDescription": null,
      "S3DestinationDescription": {
        "BucketARN": "arn:aws:s3:::fh-second",
        "BufferingHints": {
          "IntervalInSeconds": 60,
          "SizeInMBs": 1
        },
        "CompressionFormat": "ZIP",
        "EncryptionConfiguration": {
          "KMSEncryptionConfig": null,
          "NoEncryptionConfig": "NoEncryption"
        },
        "RoleARN": "arn:aws:iam::000000000000:role/firehose-v2",
        "CloudWatchLoggingOptions": {
          "Enabled": true,
          "LogGroupName": "second",
          "LogStreamName": "second-delivery"
        },
        "ErrorOutputPrefix": "errors/v2/",
        "Prefix": "data/v2/"
      },
      "SnowflakeDestinationDescription": null,
      "SplunkDestinationDescription": null
    }
  ],
  "HasMoreDestinations": false,
  "VersionId": "4",
  "CreateTimestamp": "2027-01-02T15:19:05.529Z",
  "DeliveryStreamEncryptionConfiguration": {
    "FailureDescription": null,
    "KeyARN": null,
    "KeyType": "",
    "Status": "DISABLED"
  },
  "FailureDescription": null,
  "LastUpdateTimestamp": "2027-01-02T15:19:05.542Z",
  "Source": null
}