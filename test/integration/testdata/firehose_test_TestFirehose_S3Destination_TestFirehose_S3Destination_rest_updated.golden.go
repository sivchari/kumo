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
        "BucketARN": "arn:aws:s3:::fh-second",
        "BufferingHints": {
          "IntervalInSeconds": 60,
          "SizeInMBs": 1
        },
        "CompressionFormat": "ZIP",
        "EncryptionConfiguration": null,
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
  "VersionId": "3",
  "CreateTimestamp": "2027-01-02T14:25:26Z",
  "DeliveryStreamEncryptionConfiguration": null,
  "FailureDescription": null,
  "LastUpdateTimestamp": "2027-01-02T14:25:26Z",
  "Source": null
}