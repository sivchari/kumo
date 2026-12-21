{
  "ImportTableDescription": {
    "ClientToken": "36ffbaa5-4637-4525-932a-ce3ef24dd6e1",
    "CloudWatchLogGroupArn": "arn:aws:logs:us-east-1:000000000000:log-group:/aws-dynamodb/imports:*",
    "EndTime": null,
    "ErrorCount": 0,
    "FailureCode": null,
    "FailureMessage": null,
    "ImportArn": "arn:aws:dynamodb:us-east-1:000000000000:table/test-roundtrip-dynamodb-json-none-dst/import/01797837214907-77700853",
    "ImportStatus": "IN_PROGRESS",
    "ImportedItemCount": 0,
    "InputCompressionType": "NONE",
    "InputFormat": "DYNAMODB_JSON",
    "InputFormatOptions": null,
    "ProcessedItemCount": 0,
    "ProcessedSizeBytes": 0,
    "S3BucketSource": {
      "S3Bucket": "test-roundtrip-dynamodb-json-none",
      "S3BucketOwner": null,
      "S3KeyPrefix": "reencoded/"
    },
    "StartTime": "2026-12-21T07:13:34.907Z",
    "TableArn": "arn:aws:dynamodb:us-east-1:000000000000:table/test-roundtrip-dynamodb-json-none-dst",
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
      "TableName": "test-roundtrip-dynamodb-json-none-dst",
      "BillingMode": "PAY_PER_REQUEST",
      "GlobalSecondaryIndexes": null,
      "OnDemandThroughput": null,
      "ProvisionedThroughput": null,
      "SSESpecification": null
    },
    "TableId": "64fb155e-62f5-4e37-a06a-db17b4045292"
  },
  "ResultMetadata": {}
}