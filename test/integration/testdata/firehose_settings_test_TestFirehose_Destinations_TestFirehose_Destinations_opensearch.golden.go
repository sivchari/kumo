{
  "DeliveryStreamARN": "arn:aws:firehose:us-east-1:000000000000:deliverystream/fh-destination-opensearch",
  "DeliveryStreamName": "fh-destination-opensearch",
  "DeliveryStreamStatus": "ACTIVE",
  "DeliveryStreamType": "DirectPut",
  "Destinations": [
    {
      "DestinationId": "257db455-a79f-49da-9b31-28ca0712c138",
      "AmazonOpenSearchServerlessDestinationDescription": null,
      "AmazonopensearchserviceDestinationDescription": {
        "BufferingHints": {
          "IntervalInSeconds": 300,
          "SizeInMBs": 5
        },
        "CloudWatchLoggingOptions": null,
        "ClusterEndpoint": "http://localhost:1",
        "DocumentIdOptions": null,
        "DomainARN": null,
        "IndexName": "events",
        "IndexRotationPeriod": "OneDay",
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
        "TypeName": null,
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
  "CreateTimestamp": "2027-01-02T15:19:05.55Z",
  "DeliveryStreamEncryptionConfiguration": {
    "FailureDescription": null,
    "KeyARN": null,
    "KeyType": "",
    "Status": "DISABLED"
  },
  "FailureDescription": null,
  "LastUpdateTimestamp": "2027-01-02T15:19:05.55Z",
  "Source": null
}