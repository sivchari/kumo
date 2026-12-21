{
  "ClientToken": "6262cdc3-7e86-498f-a685-89b785d03255",
  "CloudWatchLogGroupArn": "arn:aws:logs:us-east-1:000000000000:log-group:/aws-dynamodb/imports:*",
  "EndTime": "2026-12-21T07:09:29.705Z",
  "ErrorCount": 0,
  "FailureCode": "S3NoSuchBucket",
  "FailureMessage": "The specified bucket does not exist (Service: Amazon S3; Status Code: 404; Error Code: NoSuchBucket)",
  "ImportArn": "arn:aws:dynamodb:us-east-1:000000000000:table/test-import-nobucket-table/import/01797836969705-15beac95",
  "ImportStatus": "FAILED",
  "ImportedItemCount": 0,
  "InputCompressionType": "NONE",
  "InputFormat": "DYNAMODB_JSON",
  "InputFormatOptions": null,
  "ProcessedItemCount": 0,
  "ProcessedSizeBytes": 0,
  "S3BucketSource": {
    "S3Bucket": "test-import-bucket-that-does-not-exist",
    "S3BucketOwner": null,
    "S3KeyPrefix": null
  },
  "StartTime": "2026-12-21T07:09:29.705Z",
  "TableArn": "arn:aws:dynamodb:us-east-1:000000000000:table/test-import-nobucket-table",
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
    "TableName": "test-import-nobucket-table",
    "BillingMode": "PAY_PER_REQUEST",
    "GlobalSecondaryIndexes": null,
    "OnDemandThroughput": null,
    "ProvisionedThroughput": null,
    "SSESpecification": null
  },
  "TableId": "fb3c9638-e4a4-471b-b4a6-e0e65b14c3d9"
}