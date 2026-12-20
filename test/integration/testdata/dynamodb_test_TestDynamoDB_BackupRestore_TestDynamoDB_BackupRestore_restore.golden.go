{
  "TableDescription": {
    "ArchivalSummary": null,
    "AttributeDefinitions": [
      {
        "AttributeName": "pk",
        "AttributeType": "S"
      },
      {
        "AttributeName": "sk",
        "AttributeType": "S"
      },
      {
        "AttributeName": "gsi_pk",
        "AttributeType": "S"
      },
      {
        "AttributeName": "lsi_sk",
        "AttributeType": "S"
      }
    ],
    "BillingModeSummary": {
      "BillingMode": "PROVISIONED",
      "LastUpdateToPayPerRequestDateTime": null
    },
    "CreationDateTime": "2026-12-20T08:54:01Z",
    "DeletionProtectionEnabled": false,
    "GlobalSecondaryIndexes": [
      {
        "Backfilling": null,
        "IndexArn": "arn:aws:dynamodb:us-east-1:000000000000:table/test-backup-restore-target/index/gsi-index",
        "IndexName": "gsi-index",
        "IndexSizeBytes": 0,
        "IndexStatus": "ACTIVE",
        "ItemCount": 2,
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
          "LastDecreaseDateTime": null,
          "LastIncreaseDateTime": null,
          "NumberOfDecreasesToday": 0,
          "ReadCapacityUnits": 3,
          "WriteCapacityUnits": 4
        },
        "WarmThroughput": {
          "ReadUnitsPerSecond": 12000,
          "Status": "ACTIVE",
          "WriteUnitsPerSecond": 4000
        }
      }
    ],
    "GlobalTableSettingsReplicationMode": "",
    "GlobalTableVersion": null,
    "GlobalTableWitnesses": null,
    "ItemCount": 2,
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
    "LatestStreamArn": null,
    "LatestStreamLabel": null,
    "LocalSecondaryIndexes": [
      {
        "IndexArn": "arn:aws:dynamodb:us-east-1:000000000000:table/test-backup-restore-target/index/lsi-index",
        "IndexName": "lsi-index",
        "IndexSizeBytes": 0,
        "ItemCount": 2,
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
    "MultiRegionConsistency": "",
    "OnDemandThroughput": null,
    "ProvisionedThroughput": {
      "LastDecreaseDateTime": null,
      "LastIncreaseDateTime": null,
      "NumberOfDecreasesToday": 0,
      "ReadCapacityUnits": 5,
      "WriteCapacityUnits": 6
    },
    "Replicas": null,
    "RestoreSummary": {
      "RestoreDateTime": "2026-12-20T08:54:01.586Z",
      "RestoreInProgress": false,
      "SourceBackupArn": "arn:aws:dynamodb:us-east-1:000000000000:table/test-backup-restore-source/backup/01797756841586-d2801bb5",
      "SourceTableArn": "arn:aws:dynamodb:us-east-1:000000000000:table/test-backup-restore-source"
    },
    "SSEDescription": null,
    "StreamSpecification": null,
    "TableArn": "arn:aws:dynamodb:us-east-1:000000000000:table/test-backup-restore-target",
    "TableClassSummary": {
      "LastUpdateDateTime": "2026-12-20T08:54:01Z",
      "TableClass": "STANDARD"
    },
    "TableId": "caf07a85-3714-4431-bcd5-f52845e3e8a4",
    "TableName": "test-backup-restore-target",
    "TableSizeBytes": 0,
    "TableStatus": "ACTIVE",
    "WarmThroughput": {
      "ReadUnitsPerSecond": 12000,
      "Status": "ACTIVE",
      "WriteUnitsPerSecond": 4000
    }
  },
  "ResultMetadata": {}
}