{
  "ResultMetadata": {},
  "TableDescription": {
    "ArchivalSummary": null,
    "AttributeDefinitions": [
      {
        "AttributeName": "pk",
        "AttributeType": "S"
      }
    ],
    "BillingModeSummary": {
      "BillingMode": "PAY_PER_REQUEST",
      "LastUpdateToPayPerRequestDateTime": null
    },
    "CreationDateTime": "2026-12-20T08:54:01Z",
    "DeletionProtectionEnabled": false,
    "GlobalSecondaryIndexes": null,
    "GlobalTableSettingsReplicationMode": "",
    "GlobalTableVersion": null,
    "GlobalTableWitnesses": null,
    "ItemCount": 0,
    "KeySchema": [
      {
        "AttributeName": "pk",
        "KeyType": "HASH"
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
      "ReadCapacityUnits": 0,
      "WriteCapacityUnits": 0
    },
    "Replicas": null,
    "RestoreSummary": {
      "RestoreDateTime": "2026-12-20T08:54:01.487Z",
      "RestoreInProgress": false,
      "SourceBackupArn": "arn:aws:dynamodb:us-east-1:000000000000:table/test-cli-dynamodb-backup-source/backup/01797756841487-8150fe9f",
      "SourceTableArn": "arn:aws:dynamodb:us-east-1:000000000000:table/test-cli-dynamodb-backup-source"
    },
    "SSEDescription": null,
    "StreamSpecification": null,
    "TableArn": "arn:aws:dynamodb:us-east-1:000000000000:table/test-cli-dynamodb-backup-target",
    "TableClassSummary": {
      "LastUpdateDateTime": "2026-12-20T08:54:01Z",
      "TableClass": "STANDARD"
    },
    "TableId": "a73e4b2c-8959-408a-b787-11812d15209c",
    "TableName": "test-cli-dynamodb-backup-target",
    "TableSizeBytes": 0,
    "TableStatus": "ACTIVE",
    "WarmThroughput": {
      "ReadUnitsPerSecond": 12000,
      "Status": "ACTIVE",
      "WriteUnitsPerSecond": 4000
    }
  }
}