{
  "DBClusters": [
    {
      "AllocatedStorage": null,
      "AssociatedRoles": null,
      "AutomaticRestartTime": null,
      "AvailabilityZones": [
        "us-east-1a",
        "us-east-1b"
      ],
      "BackupRetentionPeriod": 7,
      "CharacterSetName": null,
      "CloneGroupId": null,
      "ClusterCreateTime": "2026-12-24T14:30:53.288Z",
      "CopyTagsToSnapshot": true,
      "CrossAccountClone": null,
      "DBClusterArn": "arn:aws:rds:us-east-1:000000000000:cluster:test-neptune-modify-cluster",
      "DBClusterIdentifier": "test-neptune-modify-cluster",
      "DBClusterMembers": [
        {
          "DBClusterParameterGroupStatus": "in-sync",
          "DBInstanceIdentifier": "test-neptune-modify-cluster-instance",
          "IsClusterWriter": true,
          "PromotionTier": null
        }
      ],
      "DBClusterOptionGroupMemberships": null,
      "DBClusterParameterGroup": "default.neptune1.3",
      "DBSubnetGroup": "default",
      "DatabaseName": null,
      "DbClusterResourceId": null,
      "DeletionProtection": true,
      "EarliestRestorableTime": null,
      "EnabledCloudwatchLogsExports": [
        "slowquery"
      ],
      "Endpoint": "test-neptune-modify-cluster.cluster-f25af2b7.us-east-1.neptune.amazonaws.com",
      "Engine": "neptune",
      "EngineVersion": "1.3.2.0",
      "GlobalClusterIdentifier": null,
      "HostedZoneId": null,
      "IAMDatabaseAuthenticationEnabled": true,
      "IOOptimizedNextAllowedModificationTime": null,
      "KmsKeyId": "arn:aws:kms:us-east-1:000000000000:key/neptune",
      "LatestRestorableTime": null,
      "MasterUsername": null,
      "MultiAZ": null,
      "PendingModifiedValues": null,
      "PercentProgress": null,
      "Port": 8183,
      "PreferredBackupWindow": "04:00-05:00",
      "PreferredMaintenanceWindow": "tue:06:00-tue:07:00",
      "ReadReplicaIdentifiers": null,
      "ReaderEndpoint": "test-neptune-modify-cluster.cluster-ro-68275b81.us-east-1.neptune.amazonaws.com",
      "ReplicationSourceIdentifier": null,
      "ServerlessV2ScalingConfiguration": null,
      "Status": "available",
      "StorageEncrypted": true,
      "StorageType": null,
      "VpcSecurityGroups": []
    }
  ],
  "Marker": null,
  "ResultMetadata": {}
}