{
  "ImportTableDescription": {
    "ClientToken": "7a55a587-fc96-4535-aaa5-2d19f80d4e61",
    "CloudWatchLogGroupArn": "arn:aws:logs:us-east-1:000000000000:log-group:/aws-dynamodb/imports:*",
    "EndTime": null,
    "ErrorCount": 0,
    "FailureCode": null,
    "FailureMessage": null,
    "ImportArn": "arn:aws:dynamodb:us-east-1:000000000000:table/test-roundtrip-ion-gzip-dst/import/01797837214897-f41cbb1d",
    "ImportStatus": "IN_PROGRESS",
    "ImportedItemCount": 0,
    "InputCompressionType": "GZIP",
    "InputFormat": "ION",
    "InputFormatOptions": null,
    "ProcessedItemCount": 0,
    "ProcessedSizeBytes": 0,
    "S3BucketSource": {
      "S3Bucket": "test-roundtrip-ion-gzip",
      "S3BucketOwner": null,
      "S3KeyPrefix": "out/AWSDynamoDB/01797837214897-27ba7a12/data/"
    },
    "StartTime": "2026-12-21T07:13:34.897Z",
    "TableArn": "arn:aws:dynamodb:us-east-1:000000000000:table/test-roundtrip-ion-gzip-dst",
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
      "TableName": "test-roundtrip-ion-gzip-dst",
      "BillingMode": "PAY_PER_REQUEST",
      "GlobalSecondaryIndexes": null,
      "OnDemandThroughput": null,
      "ProvisionedThroughput": null,
      "SSESpecification": null
    },
    "TableId": "1c36423b-7fce-4e71-b0c4-bd92796b71ba"
  },
  "ResultMetadata": {}
}