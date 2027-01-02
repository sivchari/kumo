{
  "DeliveryStreamARN": "arn:aws:firehose:us-east-1:000000000000:deliverystream/fh-extended-s3-destination",
  "DeliveryStreamName": "fh-extended-s3-destination",
  "DeliveryStreamStatus": "ACTIVE",
  "DeliveryStreamType": "DirectPut",
  "Destinations": [
    {
      "DestinationId": "d7e0d317-fd96-4470-9bb1-5c15c07944d0",
      "AmazonOpenSearchServerlessDestinationDescription": null,
      "AmazonopensearchserviceDestinationDescription": null,
      "ElasticsearchDestinationDescription": null,
      "ExtendedS3DestinationDescription": {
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
        "CustomTimeZone": null,
        "DataFormatConversionConfiguration": null,
        "DynamicPartitioningConfiguration": null,
        "ErrorOutputPrefix": "errors/",
        "FileExtension": null,
        "Prefix": "data/v2/",
        "ProcessingConfiguration": {
          "Enabled": true,
          "Processors": [
            {
              "Type": "Lambda",
              "Parameters": [
                {
                  "ParameterName": "LambdaArn",
                  "ParameterValue": "arn:aws:lambda:us-east-1:000000000000:function:first"
                },
                {
                  "ParameterName": "BufferSizeInMBs",
                  "ParameterValue": "1"
                }
              ]
            }
          ]
        },
        "S3BackupDescription": null,
        "S3BackupMode": "Enabled"
      },
      "HttpEndpointDestinationDescription": null,
      "IcebergDestinationDescription": null,
      "RedshiftDestinationDescription": null,
      "S3DestinationDescription": null,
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