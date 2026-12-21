{
  "ImportTableDescription": {
    "ClientToken": "b994b2f8-363a-4efc-9aea-cd4e28f35212",
    "CloudWatchLogGroupArn": "arn:aws:logs:us-east-1:000000000000:log-group:/aws-dynamodb/imports:*",
    "EndTime": null,
    "ErrorCount": 0,
    "FailureCode": null,
    "FailureMessage": null,
    "ImportArn": "arn:aws:dynamodb:us-east-1:000000000000:table/test-roundtrip-dynamodb-json-gzip-dst/import/01797837214889-93dde4b5",
    "ImportStatus": "IN_PROGRESS",
    "ImportedItemCount": 0,
    "InputCompressionType": "GZIP",
    "InputFormat": "DYNAMODB_JSON",
    "InputFormatOptions": null,
    "ProcessedItemCount": 0,
    "ProcessedSizeBytes": 0,
    "S3BucketSource": {
      "S3Bucket": "test-roundtrip-dynamodb-json-gzip",
      "S3BucketOwner": null,
      "S3KeyPrefix": "out/AWSDynamoDB/01797837214787-f0539c0e/data/"
    },
    "StartTime": "2026-12-21T07:13:34.889Z",
    "TableArn": "arn:aws:dynamodb:us-east-1:000000000000:table/test-roundtrip-dynamodb-json-gzip-dst",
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
      "TableName": "test-roundtrip-dynamodb-json-gzip-dst",
      "BillingMode": "PAY_PER_REQUEST",
      "GlobalSecondaryIndexes": null,
      "OnDemandThroughput": null,
      "ProvisionedThroughput": null,
      "SSESpecification": null
    },
    "TableId": "f80b0cdc-98f7-4517-9a27-3ffde6083c2b"
  },
  "ResultMetadata": {}
}