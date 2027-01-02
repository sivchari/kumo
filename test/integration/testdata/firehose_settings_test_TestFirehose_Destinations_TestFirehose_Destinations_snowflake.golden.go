{
  "DeliveryStreamARN": "arn:aws:firehose:us-east-1:000000000000:deliverystream/fh-destination-snowflake",
  "DeliveryStreamName": "fh-destination-snowflake",
  "DeliveryStreamStatus": "ACTIVE",
  "DeliveryStreamType": "DirectPut",
  "Destinations": [
    {
      "DestinationId": "2dac3d32-775e-4e48-9d29-35ed39c857b7",
      "AmazonOpenSearchServerlessDestinationDescription": null,
      "AmazonopensearchserviceDestinationDescription": null,
      "ElasticsearchDestinationDescription": null,
      "ExtendedS3DestinationDescription": null,
      "HttpEndpointDestinationDescription": null,
      "IcebergDestinationDescription": null,
      "RedshiftDestinationDescription": null,
      "S3DestinationDescription": null,
      "SnowflakeDestinationDescription": {
        "AccountUrl": "https://account.snowflakecomputing.com",
        "BufferingHints": {
          "IntervalInSeconds": 0,
          "SizeInMBs": 128
        },
        "CloudWatchLoggingOptions": null,
        "ContentColumnName": null,
        "DataLoadingOption": "",
        "Database": "db",
        "MetaDataColumnName": null,
        "ProcessingConfiguration": null,
        "RetryOptions": null,
        "RoleARN": "arn:aws:iam::000000000000:role/firehose",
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
          "ErrorOutputPrefix": null,
          "Prefix": "failed/"
        },
        "Schema": "public",
        "SecretsManagerConfiguration": null,
        "SnowflakeRoleConfiguration": null,
        "SnowflakeVpcConfiguration": null,
        "Table": "events",
        "User": "fh"
      },
      "SplunkDestinationDescription": null
    }
  ],
  "HasMoreDestinations": false,
  "VersionId": "1",
  "CreateTimestamp": "2027-01-02T15:19:05.538Z",
  "DeliveryStreamEncryptionConfiguration": {
    "FailureDescription": null,
    "KeyARN": null,
    "KeyType": "",
    "Status": "DISABLED"
  },
  "FailureDescription": null,
  "LastUpdateTimestamp": "2027-01-02T15:19:05.538Z",
  "Source": null
}