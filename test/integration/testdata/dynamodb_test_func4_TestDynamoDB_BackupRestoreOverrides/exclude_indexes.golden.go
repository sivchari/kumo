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
    "GlobalSecondaryIndexes": null,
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
    "LocalSecondaryIndexes": null,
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
      "RestoreDateTime": "2026-12-20T08:54:01.592Z",
      "RestoreInProgress": false,
      "SourceBackupArn": "arn:aws:dynamodb:us-east-1:000000000000:table/test-backup-overrides-source/backup/01797756841592-4301b7c8",
      "SourceTableArn": "arn:aws:dynamodb:us-east-1:000000000000:table/test-backup-overrides-source"
    },
    "SSEDescription": null,
    "StreamSpecification": null,
    "TableArn": "arn:aws:dynamodb:us-east-1:000000000000:table/test-backup-overrides-no-indexes",
    "TableClassSummary": {
      "LastUpdateDateTime": "2026-12-20T08:54:01Z",
      "TableClass": "STANDARD"
    },
    "TableId": "2b8c3e1a-2219-4d56-a146-fa56818ae602",
    "TableName": "test-backup-overrides-no-indexes",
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