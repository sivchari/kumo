{
  "DeliveryStreamARN": "arn:aws:firehose:us-east-1:000000000000:deliverystream/fh-source-kinesis",
  "DeliveryStreamName": "fh-source-kinesis",
  "DeliveryStreamStatus": "ACTIVE",
  "DeliveryStreamType": "KinesisStreamAsSource",
  "Destinations": [
    {
      "DestinationId": "da688894-4f74-45dc-a7cf-ace23f78a00b",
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
  "CreateTimestamp": "2027-01-02T15:19:05.54Z",
  "DeliveryStreamEncryptionConfiguration": {
    "FailureDescription": null,
    "KeyARN": null,
    "KeyType": "",
    "Status": "DISABLED"
  },
  "FailureDescription": null,
  "LastUpdateTimestamp": "2027-01-02T15:19:05.54Z",
  "Source": {
    "DatabaseSourceDescription": null,
    "DirectPutSourceDescription": null,
    "KinesisStreamSourceDescription": {
      "DeliveryStartTimestamp": "2027-01-02T15:19:05.54Z",
      "KinesisStreamARN": "arn:aws:kinesis:us-east-1:000000000000:stream/fh-source",
      "RoleARN": "arn:aws:iam::000000000000:role/firehose"
    },
    "MSKSourceDescription": null
  }
}