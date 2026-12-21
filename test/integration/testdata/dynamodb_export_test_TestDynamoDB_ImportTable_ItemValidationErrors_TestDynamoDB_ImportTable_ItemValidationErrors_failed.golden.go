{
  "ClientToken": "bc94a720-bad6-4ba0-9ed7-e83e40d4c76a",
  "CloudWatchLogGroupArn": "arn:aws:logs:us-east-1:000000000000:log-group:/aws-dynamodb/imports:*",
  "EndTime": "2026-12-21T07:09:29.703Z",
  "ErrorCount": 3,
  "FailureCode": "ItemValidationError",
  "FailureMessage": "Some of the items failed validation checks and were not imported. Please check CloudWatch error logs for more details.",
  "ImportArn": "arn:aws:dynamodb:us-east-1:000000000000:table/test-import-invalid-table/import/01797836969703-3b0a0250",
  "ImportStatus": "FAILED",
  "ImportedItemCount": 3,
  "InputCompressionType": "NONE",
  "InputFormat": "DYNAMODB_JSON",
  "InputFormatOptions": null,
  "ProcessedItemCount": 6,
  "ProcessedSizeBytes": 191,
  "S3BucketSource": {
    "S3Bucket": "test-import-invalid-bucket",
    "S3BucketOwner": null,
    "S3KeyPrefix": "data/"
  },
  "StartTime": "2026-12-21T07:09:29.703Z",
  "TableArn": "arn:aws:dynamodb:us-east-1:000000000000:table/test-import-invalid-table",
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
    "TableName": "test-import-invalid-table",
    "BillingMode": "PAY_PER_REQUEST",
    "GlobalSecondaryIndexes": null,
    "OnDemandThroughput": null,
    "ProvisionedThroughput": null,
    "SSESpecification": null
  },
  "TableId": "b286649c-e716-4168-8bb0-cebd264fbb74"
}