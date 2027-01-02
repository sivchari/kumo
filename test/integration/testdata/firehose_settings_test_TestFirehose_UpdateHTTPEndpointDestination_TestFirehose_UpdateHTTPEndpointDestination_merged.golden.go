{
  "DeliveryStreamARN": "arn:aws:firehose:us-east-1:000000000000:deliverystream/fh-update-http",
  "DeliveryStreamName": "fh-update-http",
  "DeliveryStreamStatus": "ACTIVE",
  "DeliveryStreamType": "DirectPut",
  "Destinations": [
    {
      "DestinationId": "b77c1509-5038-479c-9554-8285de30e9a6",
      "AmazonOpenSearchServerlessDestinationDescription": null,
      "AmazonopensearchserviceDestinationDescription": null,
      "ElasticsearchDestinationDescription": null,
      "ExtendedS3DestinationDescription": null,
      "HttpEndpointDestinationDescription": {
        "BufferingHints": {
          "IntervalInSeconds": 300,
          "SizeInMBs": 5
        },
        "CloudWatchLoggingOptions": null,
        "EndpointConfiguration": {
          "Name": "ingest",
          "Url": "http://localhost:1/v2"
        },
        "ProcessingConfiguration": null,
        "RequestConfiguration": null,
        "RetryOptions": {
          "DurationInSeconds": 30
        },
        "RoleARN": null,
        "S3BackupMode": "",
        "S3DestinationDescription": {
          "BucketARN": "arn:aws:s3:::fh-backup",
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
          "ErrorOutputPrefix": "errors/",
          "Prefix": "failed/"
        },
        "SecretsManagerConfiguration": null
      },
      "IcebergDestinationDescription": null,
      "RedshiftDestinationDescription": null,
      "S3DestinationDescription": null,
      "SnowflakeDestinationDescription": null,
      "SplunkDestinationDescription": null
    }
  ],
  "HasMoreDestinations": false,
  "VersionId": "3",
  "CreateTimestamp": "2027-01-02T15:19:05.53Z",
  "DeliveryStreamEncryptionConfiguration": {
    "FailureDescription": null,
    "KeyARN": null,
    "KeyType": "",
    "Status": "DISABLED"
  },
  "FailureDescription": null,
  "LastUpdateTimestamp": "2027-01-02T15:19:05.537Z",
  "Source": null
}