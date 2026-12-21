{
  "ClientToken": "6b4e4ac4-b774-4685-9f10-6e297ed6d2a1",
  "CloudWatchLogGroupArn": "arn:aws:logs:us-east-1:000000000000:log-group:/aws-dynamodb/imports:*",
  "EndTime": "2026-12-21T07:09:29.697Z",
  "ErrorCount": 0,
  "FailureCode": null,
  "FailureMessage": null,
  "ImportArn": "arn:aws:dynamodb:us-east-1:000000000000:table/test-import-csv-plain/import/01797836969697-bf03c029",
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
  "StartTime": "2026-12-21T07:09:29.697Z",
  "TableArn": "arn:aws:dynamodb:us-east-1:000000000000:table/test-import-csv-plain",
  "TableCreationParameters": {
    "AttributeDefinitions": [
      {
        "AttributeName": "pk",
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
    "GlobalSecondaryIndexes": null,
    "OnDemandThroughput": null,
    "ProvisionedThroughput": null,
    "SSESpecification": null
  },
  "TableId": "f4ac5d4e-0417-434c-96f0-f9c6bf375904"
}