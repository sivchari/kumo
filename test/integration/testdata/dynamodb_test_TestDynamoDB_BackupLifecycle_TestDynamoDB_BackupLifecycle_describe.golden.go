{
  "BackupDescription": {
    "BackupDetails": {
      "BackupArn": "arn:aws:dynamodb:us-east-1:000000000000:table/test-backup-lifecycle/backup/01797756841578-7a25e561",
      "BackupCreationDateTime": "2026-12-20T08:54:01.578Z",
      "BackupName": "lifecycle.backup_1",
      "BackupStatus": "AVAILABLE",
      "BackupType": "USER",
      "BackupExpiryDateTime": null,
      "BackupSizeBytes": 0
    },
    "SourceTableDetails": {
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
      "ProvisionedThroughput": {
        "ReadCapacityUnits": 5,
        "WriteCapacityUnits": 6
      },
      "TableCreationDateTime": "2026-12-20T08:54:01.577Z",
      "TableId": "bfbb358e-e9c3-4351-a950-6a8766385626",
      "TableName": "test-backup-lifecycle",
      "BillingMode": "PROVISIONED",
      "ItemCount": 2,
      "OnDemandThroughput": null,
      "TableArn": "arn:aws:dynamodb:us-east-1:000000000000:table/test-backup-lifecycle",
      "TableSizeBytes": 0
    },
    "SourceTableFeatureDetails": {
      "GlobalSecondaryIndexes": [
        {
          "IndexName": "gsi-index",
          "KeySchema": [
            {
              "AttributeName": "gsi_pk",
              "KeyType": "HASH"
            }
          ],
          "OnDemandThroughput": null,
          "Projection": {
            "NonKeyAttributes": null,
            "ProjectionType": "ALL"
          },
          "ProvisionedThroughput": {
            "ReadCapacityUnits": 3,
            "WriteCapacityUnits": 4
          }
        }
      ],
      "LocalSecondaryIndexes": [
        {
          "IndexName": "lsi-index",
          "KeySchema": [
            {
              "AttributeName": "pk",
              "KeyType": "HASH"
            },
            {
              "AttributeName": "lsi_sk",
              "KeyType": "RANGE"
            }
          ],
          "Projection": {
            "NonKeyAttributes": null,
            "ProjectionType": "KEYS_ONLY"
          }
        }
      ],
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