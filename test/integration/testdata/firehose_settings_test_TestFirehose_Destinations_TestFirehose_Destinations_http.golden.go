{
  "DeliveryStreamARN": "arn:aws:firehose:us-east-1:000000000000:deliverystream/fh-destination-http",
  "DeliveryStreamName": "fh-destination-http",
  "DeliveryStreamStatus": "ACTIVE",
  "DeliveryStreamType": "DirectPut",
  "Destinations": [
    {
      "DestinationId": "8058f796-41f4-4b2e-a5c5-fc28dfb523d7",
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
          "Url": "http://localhost:1/ingest"
        },
        "ProcessingConfiguration": null,
        "RequestConfiguration": {
          "CommonAttributes": [
            {
              "AttributeName": "env",
              "AttributeValue": "test"
            }
          ],
          "ContentEncoding": "GZIP"
        },
        "RetryOptions": {
          "DurationInSeconds": 30
        },
        "RoleARN": "arn:aws:iam::000000000000:role/firehose",
        "S3BackupMode": "AllData",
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
          "ErrorOutputPrefix": null,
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
  "VersionId": "1",
  "CreateTimestamp": "2027-01-02T15:19:05.545Z",
  "DeliveryStreamEncryptionConfiguration": {
    "FailureDescription": null,
    "KeyARN": null,
    "KeyType": "",
    "Status": "DISABLED"
  },
  "FailureDescription": null,
  "LastUpdateTimestamp": "2027-01-02T15:19:05.545Z",
  "Source": null
}