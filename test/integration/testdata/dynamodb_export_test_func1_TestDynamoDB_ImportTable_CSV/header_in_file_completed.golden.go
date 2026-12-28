{
  "ClientToken": "0b49c5c6-1fb7-4043-965f-e886bf2879a5",
  "CloudWatchLogGroupArn": "arn:aws:logs:us-east-1:000000000000:log-group:/aws-dynamodb/imports:*",
  "EndTime": "2026-12-28T18:54:21.69Z",
  "ErrorCount": 0,
  "FailureCode": null,
  "FailureMessage": null,
  "ImportArn": "arn:aws:dynamodb:us-east-1:000000000000:table/test-import-csv-plain/import/01798484061690-6b750a93",
  "ImportStatus": "COMPLETED",
  "ImportedItemCount": 3,
  "InputCompressionType": "NONE",
  "InputFormat": "CSV",
  "InputFormatOptions": null,
  "ProcessedItemCount": 3,
  "ProcessedSizeBytes": 51,
  "S3BucketSource": {
    "S3Bucket": "test-import-csv-bucket",
    "S3BucketOwner": null,
    "S3KeyPrefix": "plain/"
  },
  "StartTime": "2026-12-28T18:54:21.69Z",
  "TableArn": "arn:aws:dynamodb:us-east-1:000000000000:table/test-import-csv-plain",
  "TableCreationParameters": {
    "AttributeDefinitions": [
      {
        "AttributeName": "pk",
        "AttributeType": "S"
      },
      {
        "AttributeName": "name",
        "AttributeType": "S"
      }
    ],
    "KeySchema": [
      {
        "AttributeName": "pk",
        "KeyType": "HASH"
      }
    ],
    "TableName": "test-import-csv-plain",
    "BillingMode": "PAY_PER_REQUEST",
    "GlobalSecondaryIndexes": [
      {
        "IndexName": "by-name",
        "KeySchema": [
          {
            "AttributeName": "name",
            "KeyType": "HASH"
          }
        ],
        "Projection": {
          "NonKeyAttributes": null,
          "ProjectionType": "KEYS_ONLY"
        },
        "OnDemandThroughput": null,
        "ProvisionedThroughput": null,
        "WarmThroughput": null
      }
    ],
    "OnDemandThroughput": null,
    "ProvisionedThroughput": null,
    "SSESpecification": null
  },
  "TableId": "1116690f-1f6f-4b18-81a4-cc1d48fea662"
}