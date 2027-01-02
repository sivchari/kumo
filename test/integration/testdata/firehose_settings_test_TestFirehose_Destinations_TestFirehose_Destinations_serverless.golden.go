{
  "DeliveryStreamARN": "arn:aws:firehose:us-east-1:000000000000:deliverystream/fh-destination-serverless",
  "DeliveryStreamName": "fh-destination-serverless",
  "DeliveryStreamStatus": "ACTIVE",
  "DeliveryStreamType": "DirectPut",
  "Destinations": [
    {
      "DestinationId": "59464db5-3280-4954-a573-8c2d8b10d47a",
      "AmazonOpenSearchServerlessDestinationDescription": {
        "BufferingHints": {
          "IntervalInSeconds": 300,
          "SizeInMBs": 5
        },
        "CloudWatchLoggingOptions": null,
        "CollectionEndpoint": "http://localhost:1",
        "IndexName": "events",
        "ProcessingConfiguration": null,
        "RetryOptions": null,
        "RoleARN": "arn:aws:iam::000000000000:role/firehose",
        "S3BackupMode": "FailedDocumentsOnly",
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
        "VpcConfigurationDescription": {
          "RoleARN": "arn:aws:iam::000000000000:role/firehose",
          "SecurityGroupIds": [
            "sg-1"
          ],
          "SubnetIds": [
            "subnet-1"
          ],
          "VpcId": null
        }
      },
      "AmazonopensearchserviceDestinationDescription": null,
      "ElasticsearchDestinationDescription": null,
      "ExtendedS3DestinationDescription": null,
      "HttpEndpointDestinationDescription": null,
      "IcebergDestinationDescription": null,
      "RedshiftDestinationDescription": null,
      "S3DestinationDescription": null,
      "SnowflakeDestinationDescription": null,
      "SplunkDestinationDescription": null
    }
  ],
  "HasMoreDestinations": false,
  "VersionId": "1",
  "CreateTimestamp": "2027-01-02T15:19:05.529Z",
  "DeliveryStreamEncryptionConfiguration": {
    "FailureDescription": null,
    "KeyARN": null,
    "KeyType": "",
    "Status": "DISABLED"
  },
  "FailureDescription": null,
  "LastUpdateTimestamp": "2027-01-02T15:19:05.529Z",
  "Source": null
}