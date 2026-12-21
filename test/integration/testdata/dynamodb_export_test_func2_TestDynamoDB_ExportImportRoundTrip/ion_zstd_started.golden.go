{
  "ImportTableDescription": {
    "ClientToken": "b70836ae-4f80-4780-ba77-05aa2c822160",
    "CloudWatchLogGroupArn": "arn:aws:logs:us-east-1:000000000000:log-group:/aws-dynamodb/imports:*",
    "EndTime": null,
    "ErrorCount": 0,
    "FailureCode": null,
    "FailureMessage": null,
    "ImportArn": "arn:aws:dynamodb:us-east-1:000000000000:table/test-roundtrip-ion-zstd-dst/import/01797837214915-e0ba1117",
    "ImportStatus": "IN_PROGRESS",
    "ImportedItemCount": 0,
    "InputCompressionType": "ZSTD",
    "InputFormat": "ION",
    "InputFormatOptions": null,
    "ProcessedItemCount": 0,
    "ProcessedSizeBytes": 0,
    "S3BucketSource": {
      "S3Bucket": "test-roundtrip-ion-zstd",
      "S3BucketOwner": null,
      "S3KeyPrefix": "reencoded/"
    },
    "StartTime": "2026-12-21T07:13:34.915Z",
    "TableArn": "arn:aws:dynamodb:us-east-1:000000000000:table/test-roundtrip-ion-zstd-dst",
    "TableCreationParameters": {
      "AttributeDefinitions": [
        {
          "AttributeName": "pk",
          "AttributeType": "S"
        },
        {
          "AttributeName": "sk",
          "AttributeType": "N"
        }
      ],
      "KeySchema": [
        {
          "AttributeName": "pk",
          "KeyType": "HASH"
        },
        {
          "AttributeName": "sk",
          "KeyType": "RANGE"
        }
      ],
      "TableName": "test-roundtrip-ion-zstd-dst",
      "BillingMode": "PAY_PER_REQUEST",
      "GlobalSecondaryIndexes": null,
      "OnDemandThroughput": null,
      "ProvisionedThroughput": null,
      "SSESpecification": null
    },
    "TableId": "6e68e5fa-7495-49ed-85af-745cd6d04e54"
  },
  "ResultMetadata": {}
}