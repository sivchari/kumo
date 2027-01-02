{
  "DeliveryStreamARN": "arn:aws:firehose:us-east-1:000000000000:deliverystream/fh-s3-destination",
  "DeliveryStreamName": "fh-s3-destination",
  "DeliveryStreamStatus": "ACTIVE",
  "DeliveryStreamType": "DirectPut",
  "Destinations": [
    {
      "DestinationId": "8bedee2b-0630-4d3d-b7e9-9d71c449d7db",
      "AmazonOpenSearchServerlessDestinationDescription": null,
      "AmazonopensearchserviceDestinationDescription": null,
      "ElasticsearchDestinationDescription": null,
      "ExtendedS3DestinationDescription": null,
      "HttpEndpointDestinationDescription": null,
      "IcebergDestinationDescription": null,
      "RedshiftDestinationDescription": null,
      "S3DestinationDescription": {
        "BucketARN": "arn:aws:s3:::fh-first",
        "BufferingHints": {
          "IntervalInSeconds": 120,
          "SizeInMBs": 64
        },
        "CompressionFormat": "GZIP",
        "EncryptionConfiguration": null,
        "RoleARN": "arn:aws:iam::000000000000:role/firehose",
        "CloudWatchLoggingOptions": {
          "Enabled": true,
          "LogGroupName": "first",
          "LogStreamName": "first-delivery"
        },
        "ErrorOutputPrefix": "errors/",
        "Prefix": "data/v2/"
      },
      "SnowflakeDestinationDescription": null,
      "SplunkDestinationDescription": null
    }
  ],
  "HasMoreDestinations": false,
  "VersionId": "2",
  "CreateTimestamp": "2027-01-02T14:25:26Z",
  "DeliveryStreamEncryptionConfiguration": null,
  "FailureDescription": null,
  "LastUpdateTimestamp": "2027-01-02T14:25:26Z",
  "Source": null
}