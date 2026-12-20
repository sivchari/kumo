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
        "IndexArn": "arn:aws:dynamodb:us-east-1:000000000000:table/test-backup-overrides-throughput/index/gsi-index",
        "IndexName": "gsi-index",
        "IndexSizeBytes": 0,
        "IndexStatus": "ACTIVE",
        "ItemCount": 1,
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
          "ReadCapacityUnits": 21,
          "WriteCapacityUnits": 22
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
    "ItemCount": 1,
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
        "IndexArn": "arn:aws:dynamodb:us-east-1:000000000000:table/test-backup-overrides-throughput/index/lsi-index",
        "IndexName": "lsi-index",
        "IndexSizeBytes": 0,
        "ItemCount": 1,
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
      "ReadCapacityUnits": 11,
      "WriteCapacityUnits": 12
    },
    "Replicas": null,
    "RestoreSummary": {
      "RestoreDateTime": "2026-12-20T08:54:01.592Z",
      "RestoreInProgress": false,
      "SourceBackupArn": "arn:aws:dynamodb:us-east-1:000000000000:table/test-backup-overrides-source/backup/01797756841592-4301b7c8",
      "SourceTableArn": "arn:aws:dynamodb:us-east-1:000000000000:table/test-backup-overrides-source"
    },
    "SSEDescription": null,
    "StreamSpecification": null,
    "TableArn": "arn:aws:dynamodb:us-east-1:000000000000:table/test-backup-overrides-throughput",
    "TableClassSummary": {
      "LastUpdateDateTime": "2026-12-20T08:54:01Z",
      "TableClass": "STANDARD"
    },
    "TableId": "d6d9bbac-9d29-4f44-85af-9484bd55af67",
    "TableName": "test-backup-overrides-throughput",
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