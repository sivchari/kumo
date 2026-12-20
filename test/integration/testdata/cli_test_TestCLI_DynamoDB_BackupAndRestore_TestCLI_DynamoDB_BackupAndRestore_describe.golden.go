{
  "BackupDescription": {
    "BackupDetails": {
      "BackupArn": "arn:aws:dynamodb:us-east-1:000000000000:table/test-cli-dynamodb-backup-source/backup/01797756841487-8150fe9f",
      "BackupCreationDateTime": "2026-12-20T08:54:01.487Z",
      "BackupExpiryDateTime": null,
      "BackupName": "cli-backup",
      "BackupSizeBytes": 0,
      "BackupStatus": "AVAILABLE",
      "BackupType": "USER"
    },
    "SourceTableDetails": {
      "BillingMode": "PAY_PER_REQUEST",
      "ItemCount": 0,
      "KeySchema": [
        {
          "AttributeName": "pk",
          "KeyType": "HASH"
        }
      ],
      "OnDemandThroughput": null,
      "ProvisionedThroughput": {
        "ReadCapacityUnits": 0,
        "WriteCapacityUnits": 0
      },
      "TableArn": "arn:aws:dynamodb:us-east-1:000000000000:table/test-cli-dynamodb-backup-source",
      "TableCreationDateTime": "2026-12-20T08:54:01.466Z",
      "TableId": "abd83140-1de4-4896-b2df-de06cc03e071",
      "TableName": "test-cli-dynamodb-backup-source",
      "TableSizeBytes": 0
    },
    "SourceTableFeatureDetails": {
      "GlobalSecondaryIndexes": null,
      "LocalSecondaryIndexes": null,
      "SSEDescription": null,
      "StreamDescription": null,
      "TimeToLiveDescription": {
        "AttributeName": null,
        "TimeToLiveStatus": "DISABLED"
      }
    }
  },
  "ResultMetadata": {}
}