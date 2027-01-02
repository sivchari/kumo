{
  "DeliveryStreamARN": "arn:aws:firehose:us-east-1:000000000000:deliverystream/fh-destination-redshift",
  "DeliveryStreamName": "fh-destination-redshift",
  "DeliveryStreamStatus": "ACTIVE",
  "DeliveryStreamType": "DirectPut",
  "Destinations": [
    {
      "DestinationId": "2b477b13-79b9-4d44-8a62-677794ccea71",
      "AmazonOpenSearchServerlessDestinationDescription": null,
      "AmazonopensearchserviceDestinationDescription": null,
      "ElasticsearchDestinationDescription": null,
      "ExtendedS3DestinationDescription": null,
      "HttpEndpointDestinationDescription": null,
      "IcebergDestinationDescription": null,
      "RedshiftDestinationDescription": {
        "ClusterJDBCURL": "jdbc:redshift://localhost:5439/dev",
        "CopyCommand": {
          "DataTableName": "events",
          "CopyOptions": "json 'auto'",
          "DataTableColumns": null
        },
        "RoleARN": "arn:aws:iam::000000000000:role/firehose",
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
        "CloudWatchLoggingOptions": null,
        "ProcessingConfiguration": null,
        "RetryOptions": {
          "DurationInSeconds": 3600
        },
        "S3BackupDescription": {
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
        "S3BackupMode": "Enabled",
        "SecretsManagerConfiguration": null,
        "Username": "fh"
      },
      "S3DestinationDescription": null,
      "SnowflakeDestinationDescription": null,
      "SplunkDestinationDescription": null
    }
  ],
  "HasMoreDestinations": false,
  "VersionId": "1",
  "CreateTimestamp": "2027-01-02T15:19:05.547Z",
  "DeliveryStreamEncryptionConfiguration": {
    "FailureDescription": null,
    "KeyARN": null,
    "KeyType": "",
    "Status": "DISABLED"
  },
  "FailureDescription": null,
  "LastUpdateTimestamp": "2027-01-02T15:19:05.547Z",
  "Source": null
}