{
  "cluster": {
    "AllocatedStorage": null,
    "AssociatedRoles": null,
    "AutomaticRestartTime": null,
    "AvailabilityZones": null,
    "BackupRetentionPeriod": 1,
    "CharacterSetName": null,
    "CloneGroupId": null,
    "ClusterCreateTime": "2026-12-29T02:13:12.233Z",
    "CopyTagsToSnapshot": null,
    "CrossAccountClone": null,
    "DBClusterArn": "arn:aws:rds:us-east-1:000000000000:cluster:test-neptune-renamed-cluster",
    "DBClusterIdentifier": "test-neptune-renamed-cluster",
    "DBClusterMembers": [
      {
        "DBClusterParameterGroupStatus": "in-sync",
        "DBInstanceIdentifier": "test-neptune-renamed-instance",
        "IsClusterWriter": true,
        "PromotionTier": null
      }
    ],
    "DBClusterOptionGroupMemberships": null,
    "DBClusterParameterGroup": "default.neptune1.3",
    "DBSubnetGroup": null,
    "DatabaseName": null,
    "DbClusterResourceId": "cluster-098B7767F495486C8269058BCA",
    "DeletionProtection": null,
    "EarliestRestorableTime": null,
    "EnabledCloudwatchLogsExports": null,
    "Endpoint": "test-neptune-renamed-cluster.cluster-566fb28b.us-east-1.neptune.amazonaws.com",
    "Engine": "neptune",
    "EngineVersion": "1.3.0.0",
    "GlobalClusterIdentifier": null,
    "HostedZoneId": null,
    "IAMDatabaseAuthenticationEnabled": false,
    "IOOptimizedNextAllowedModificationTime": null,
    "KmsKeyId": null,
    "LatestRestorableTime": null,
    "MasterUsername": null,
    "MultiAZ": null,
    "PendingModifiedValues": null,
    "PercentProgress": null,
    "Port": 8182,
    "PreferredBackupWindow": "07:00-07:30",
    "PreferredMaintenanceWindow": "mon:09:00-mon:09:30",
    "ReadReplicaIdentifiers": null,
    "ReaderEndpoint": "test-neptune-renamed-cluster.cluster-ro-9b5d3655.us-east-1.neptune.amazonaws.com",
    "ReplicationSourceIdentifier": null,
    "ServerlessV2ScalingConfiguration": null,
    "Status": "available",
    "StorageEncrypted": null,
    "StorageType": null,
    "VpcSecurityGroups": null
  },
  "cluster_host": "test-neptune-renamed-cluster",
  "instance": {
    "AllocatedStorage": null,
    "AutoMinorVersionUpgrade": null,
    "AvailabilityZone": null,
    "BackupRetentionPeriod": null,
    "CACertificateIdentifier": null,
    "CharacterSetName": null,
    "CopyTagsToSnapshot": null,
    "DBClusterIdentifier": "test-neptune-renamed-cluster",
    "DBInstanceArn": "arn:aws:rds:us-east-1:000000000000:db:test-neptune-renamed-instance",
    "DBInstanceClass": "db.r5.large",
    "DBInstanceIdentifier": "test-neptune-renamed-instance",
    "DBInstanceStatus": "available",
    "DBName": null,
    "DBParameterGroups": [
      {
        "DBParameterGroupName": "default.neptune1.3",
        "ParameterApplyStatus": "in-sync"
      }
    ],
    "DBSecurityGroups": null,
    "DBSubnetGroup": null,
    "DbInstancePort": null,
    "DbiResourceId": null,
    "DeletionProtection": null,
    "DomainMemberships": null,
    "EnabledCloudwatchLogsExports": null,
    "Endpoint": {
      "Address": "test-neptune-renamed-instance.87aa24ec.us-east-1.neptune.amazonaws.com",
      "HostedZoneId": null,
      "Port": 8182
    },
    "Engine": "neptune",
    "EngineVersion": "1.3.0.0",
    "EnhancedMonitoringResourceArn": null,
    "IAMDatabaseAuthenticationEnabled": null,
    "InstanceCreateTime": "2026-12-29T02:13:12.234Z",
    "Iops": null,
    "KmsKeyId": null,
    "LatestRestorableTime": null,
    "LicenseModel": null,
    "MasterUsername": null,
    "MonitoringInterval": null,
    "MonitoringRoleArn": null,
    "MultiAZ": null,
    "OptionGroupMemberships": null,
    "PendingModifiedValues": null,
    "PerformanceInsightsEnabled": null,
    "PerformanceInsightsKMSKeyId": null,
    "PreferredBackupWindow": null,
    "PreferredMaintenanceWindow": null,
    "PromotionTier": null,
    "PubliclyAccessible": null,
    "ReadReplicaDBClusterIdentifiers": null,
    "ReadReplicaDBInstanceIdentifiers": null,
    "ReadReplicaSourceDBInstanceIdentifier": null,
    "SecondaryAvailabilityZone": null,
    "StatusInfos": null,
    "StorageEncrypted": null,
    "StorageType": null,
    "TdeCredentialArn": null,
    "Timezone": null,
    "VpcSecurityGroups": null
  },
  "instance_host": "test-neptune-renamed-instance",
  "invalid_cluster": {
    "Code": "InvalidParameterValue",
    "HTTPStatus": 400,
    "Message": "Invalid value \"ends-with-\" for NewDBClusterIdentifier. It must be 1 to 63 letters, numbers or hyphens, start with a letter, and neither end with a hyphen nor contain two in a row."
  },
  "invalid_instance": {
    "Code": "InvalidParameterValue",
    "HTTPStatus": 400,
    "Message": "Invalid value \"two--hyphens\" for NewDBInstanceIdentifier. It must be 1 to 63 letters, numbers or hyphens, start with a letter, and neither end with a hyphen nor contain two in a row."
  },
  "old_cluster": {
    "Code": "DBClusterNotFoundFault",
    "HTTPStatus": 404,
    "Message": "DB cluster not found: test-neptune-rename-cluster"
  },
  "old_instance": {
    "Code": "DBInstanceNotFound",
    "HTTPStatus": 404,
    "Message": "DB instance not found: test-neptune-rename-instance"
  },
  "reader_host": "test-neptune-renamed-cluster",
  "tags": [
    {
      "Key": "env",
      "Value": "test"
    }
  ],
  "taken_cluster": {
    "Code": "DBClusterAlreadyExistsFault",
    "HTTPStatus": 400,
    "Message": "DB cluster already exists: test-neptune-rename-other-cluster"
  },
  "taken_instance": {
    "Code": "DBInstanceAlreadyExists",
    "HTTPStatus": 400,
    "Message": "DB instance already exists: test-neptune-rename-other-instance"
  }
}