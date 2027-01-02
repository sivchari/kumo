{
  "DeliveryStreamARN": "arn:aws:firehose:us-east-1:000000000000:deliverystream/fh-extended-s3-destination",
  "DeliveryStreamName": "fh-extended-s3-destination",
  "DeliveryStreamStatus": "ACTIVE",
  "DeliveryStreamType": "DirectPut",
  "Destinations": [
    {
      "DestinationId": "348d9fc7-6d91-4275-b2e8-1c89fe9d6178",
      "AmazonOpenSearchServerlessDestinationDescription": null,
      "AmazonopensearchserviceDestinationDescription": null,
      "ElasticsearchDestinationDescription": null,
      "ExtendedS3DestinationDescription": {
        "BucketARN": "arn:aws:s3:::fh-second",
        "BufferingHints": {
          "IntervalInSeconds": 60,
          "SizeInMBs": 1
        },
        "CompressionFormat": "ZIP",
        "EncryptionConfiguration": {
          "KMSEncryptionConfig": {
            "AWSKMSKeyARN": "arn:aws:kms:us-east-1:000000000000:key/first"
          },
          "NoEncryptionConfig": ""
        },
        "RoleARN": "arn:aws:iam::000000000000:role/firehose-v2",
        "CloudWatchLoggingOptions": {
          "Enabled": true,
          "LogGroupName": "second",
          "LogStreamName": "second-delivery"
        },
        "CustomTimeZone": "Asia/Tokyo",
        "DataFormatConversionConfiguration": {
          "Enabled": false,
          "InputFormatConfiguration": {
            "Deserializer": {
              "HiveJsonSerDe": null,
              "OpenXJsonSerDe": {
                "CaseInsensitive": null,
                "ColumnToJsonKeyMappings": {
                  "ts": "time"
                },
                "ConvertDotsInJsonKeysToUnderscores": null
              }
            }
          },
          "OutputFormatConfiguration": {
            "Serializer": {
              "OrcSerDe": null,
              "ParquetSerDe": {
                "BlockSizeBytes": null,
                "Compression": "SNAPPY",
                "EnableDictionaryCompression": null,
                "MaxPaddingBytes": null,
                "PageSizeBytes": null,
                "WriterVersion": ""
              }
            }
          },
          "SchemaConfiguration": {
            "CatalogId": null,
            "DatabaseName": "db",
            "Region": null,
            "RoleARN": "arn:aws:iam::000000000000:role/firehose",
            "TableName": "events",
            "VersionId": null
          }
        },
        "DynamicPartitioningConfiguration": {
          "Enabled": true,
          "RetryOptions": {
            "DurationInSeconds": 60
          }
        },
        "ErrorOutputPrefix": "errors/v2/",
        "FileExtension": ".json",
        "Prefix": "data/v2/",
        "ProcessingConfiguration": {
          "Enabled": true,
          "Processors": [
            {
              "Type": "Lambda",
              "Parameters": [
                {
                  "ParameterName": "LambdaArn",
                  "ParameterValue": "arn:aws:lambda:us-east-1:000000000000:function:second"
                },
                {
                  "ParameterName": "BufferSizeInMBs",
                  "ParameterValue": "1"
                }
              ]
            }
          ]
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
          "Prefix": "raw/v2/"
        },
        "S3BackupMode": "Disabled"
      },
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
        "EncryptionConfiguration": {
          "KMSEncryptionConfig": {
            "AWSKMSKeyARN": "arn:aws:kms:us-east-1:000000000000:key/first"
          },
          "NoEncryptionConfig": ""
        },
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
  "CreateTimestamp": "2027-01-02T15:19:05.529Z",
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