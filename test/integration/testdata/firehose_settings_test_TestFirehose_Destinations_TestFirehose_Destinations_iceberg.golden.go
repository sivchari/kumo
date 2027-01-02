{
  "DeliveryStreamARN": "arn:aws:firehose:us-east-1:000000000000:deliverystream/fh-destination-iceberg",
  "DeliveryStreamName": "fh-destination-iceberg",
  "DeliveryStreamStatus": "ACTIVE",
  "DeliveryStreamType": "DirectPut",
  "Destinations": [
    {
      "DestinationId": "1f80752c-a9b9-4b43-a5cb-8c8eedecad09",
      "AmazonOpenSearchServerlessDestinationDescription": null,
      "AmazonopensearchserviceDestinationDescription": null,
      "ElasticsearchDestinationDescription": null,
      "ExtendedS3DestinationDescription": null,
      "HttpEndpointDestinationDescription": null,
      "IcebergDestinationDescription": {
        "AppendOnly": true,
        "BufferingHints": {
          "IntervalInSeconds": 300,
          "SizeInMBs": 5
        },
        "CatalogConfiguration": {
          "CatalogARN": "arn:aws:glue:us-east-1:000000000000:catalog",
          "WarehouseLocation": null
        },
        "CloudWatchLoggingOptions": null,
        "DestinationTableConfigurationList": [
          {
            "DestinationDatabaseName": "db",
            "DestinationTableName": "events",
            "PartitionSpec": null,
            "S3ErrorOutputPrefix": null,
            "UniqueKeys": [
              "id"
            ]
          }
        ],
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
        "SchemaEvolutionConfiguration": null,
        "TableCreationConfiguration": null
      },
      "RedshiftDestinationDescription": null,
      "S3DestinationDescription": null,
      "SnowflakeDestinationDescription": null,
      "SplunkDestinationDescription": null
    }
  ],
  "HasMoreDestinations": false,
  "VersionId": "1",
  "CreateTimestamp": "2027-01-02T15:19:05.541Z",
  "DeliveryStreamEncryptionConfiguration": {
    "FailureDescription": null,
    "KeyARN": null,
    "KeyType": "",
    "Status": "DISABLED"
  },
  "FailureDescription": null,
  "LastUpdateTimestamp": "2027-01-02T15:19:05.541Z",
  "Source": null
}