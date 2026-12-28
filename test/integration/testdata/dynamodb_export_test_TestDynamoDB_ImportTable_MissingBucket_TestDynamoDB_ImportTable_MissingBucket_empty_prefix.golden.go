{
  "ClientToken": "09e04a70-41fe-41fd-b6c1-ab83ad3587d2",
  "CloudWatchLogGroupArn": "arn:aws:logs:us-east-1:000000000000:log-group:/aws-dynamodb/imports:*",
  "EndTime": "2026-12-28T18:54:21.708Z",
  "ErrorCount": 0,
  "FailureCode": "S3NoSuchKey",
  "FailureMessage": "The specified key does not exist (Service: Amazon S3; Status Code: 404; Error Code: NoSuchKey)",
  "ImportArn": "arn:aws:dynamodb:us-east-1:000000000000:table/test-import-nobucket-table/import/01798484061708-1b393109",
  "ImportStatus": "FAILED",
  "ImportedItemCount": 0,
  "InputCompressionType": "NONE",
  "InputFormat": "DYNAMODB_JSON",
  "InputFormatOptions": null,
  "ProcessedItemCount": 0,
  "ProcessedSizeBytes": 0,
  "S3BucketSource": {
    "S3Bucket": "test-import-empty-prefix-bucket",
    "S3BucketOwner": null,
    "S3KeyPrefix": "nothing/"
  },
  "StartTime": "2026-12-28T18:54:21.708Z",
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
  "TableId": "d814c869-52cc-404f-aaa6-c395f1d5e4b2"
}