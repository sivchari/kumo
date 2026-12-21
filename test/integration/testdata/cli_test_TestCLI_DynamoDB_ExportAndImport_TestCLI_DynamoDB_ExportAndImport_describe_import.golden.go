{
  "ImportTableDescription": {
    "ClientToken": "c7437d38-f722-4b61-80a8-cde9ec904f43",
    "CloudWatchLogGroupArn": "arn:aws:logs:us-east-1:000000000000:log-group:/aws-dynamodb/imports:*",
    "EndTime": "2026-12-21T07:12:59.829Z",
    "ErrorCount": 0,
    "FailureCode": null,
    "FailureMessage": null,
    "ImportArn": "arn:aws:dynamodb:us-east-1:000000000000:table/test-cli-dynamodb-export-target-1797837179718217000/import/01797837179828-f9fccf5b",
    "ImportStatus": "COMPLETED",
    "ImportedItemCount": 1,
    "InputCompressionType": "GZIP",
    "InputFormat": "DYNAMODB_JSON",
    "InputFormatOptions": null,
    "ProcessedItemCount": 1,
    "ProcessedSizeBytes": 52,
    "S3BucketSource": {
      "S3Bucket": "test-cli-dynamodb-export-bucket",
      "S3BucketOwner": null,
      "S3KeyPrefix": "cli/AWSDynamoDB/01797837179768-c3e90d1d/data/"
    },
    "StartTime": "2026-12-21T07:12:59.828Z",
    "TableArn": "arn:aws:dynamodb:us-east-1:000000000000:table/test-cli-dynamodb-export-target-1797837179718217000",
    "TableCreationParameters": {
      "AttributeDefinitions": [
        {
          "AttributeName": "pk",
          "AttributeType": "S"
        }
      ],
      "BillingMode": "PAY_PER_REQUEST",
      "GlobalSecondaryIndexes": null,
      "KeySchema": [
        {
          "AttributeName": "pk",
          "KeyType": "HASH"
        }
      ],
      "OnDemandThroughput": null,
      "ProvisionedThroughput": null,
      "SSESpecification": null,
      "TableName": "test-cli-dynamodb-export-target-1797837179718217000"
    },
    "TableId": "17a3633b-3f31-4c8d-9f37-f357e8748be2"
  },
  "ResultMetadata": {}
}