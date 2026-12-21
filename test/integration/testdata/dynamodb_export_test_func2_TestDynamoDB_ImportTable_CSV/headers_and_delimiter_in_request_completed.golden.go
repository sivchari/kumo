{
  "ClientToken": "52067ff7-a9f2-410e-8dc4-85739ea83556",
  "CloudWatchLogGroupArn": "arn:aws:logs:us-east-1:000000000000:log-group:/aws-dynamodb/imports:*",
  "EndTime": "2026-12-21T07:09:29.698Z",
  "ErrorCount": 0,
  "FailureCode": null,
  "FailureMessage": null,
  "ImportArn": "arn:aws:dynamodb:us-east-1:000000000000:table/test-import-csv-headers/import/01797836969698-8f975650",
  "ImportStatus": "COMPLETED",
  "ImportedItemCount": 2,
  "InputCompressionType": "GZIP",
  "InputFormat": "CSV",
  "InputFormatOptions": {
    "Csv": {
      "Delimiter": ";",
      "HeaderList": [
        "pk",
        "name",
        "age"
      ]
    }
  },
  "ProcessedItemCount": 2,
  "ProcessedSizeBytes": 44,
  "S3BucketSource": {
    "S3Bucket": "test-import-csv-bucket",
    "S3BucketOwner": null,
    "S3KeyPrefix": "headers/"
  },
  "StartTime": "2026-12-21T07:09:29.698Z",
  "TableArn": "arn:aws:dynamodb:us-east-1:000000000000:table/test-import-csv-headers",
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
    "TableName": "test-import-csv-headers",
    "BillingMode": "PAY_PER_REQUEST",
    "GlobalSecondaryIndexes": null,
    "OnDemandThroughput": null,
    "ProvisionedThroughput": null,
    "SSESpecification": null
  },
  "TableId": "0730f776-5dcb-4844-a185-7e876bdded51"
}