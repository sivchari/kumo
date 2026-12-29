{
  "cluster": {
    "AssociatedRoles": null,
    "AvailabilityZones": null,
    "BackupRetentionPeriod": 1,
    "CloneGroupId": null,
    "ClusterCreateTime": "2026-12-29T02:13:12.255Z",
    "DBClusterArn": "arn:aws:rds:us-east-1:000000000000:cluster:test-docdb-renamed-cluster",
    "DBClusterIdentifier": "test-docdb-renamed-cluster",
    "DBClusterMembers": [
      {
        "DBClusterParameterGroupStatus": "in-sync",
        "DBInstanceIdentifier": "test-docdb-renamed-instance",
        "IsClusterWriter": true,
        "PromotionTier": null
      }
    ],
    "DBClusterParameterGroup": "default.docdb5.0",
    "DBSubnetGroup": null,
    "DbClusterResourceId": "cluster-BA751D4E96B748A3B6B2C3D919",
    "DeletionProtection": false,
    "EarliestRestorableTime": null,
    "EnabledCloudwatchLogsExports": null,
    "Endpoint": "test-docdb-renamed-cluster.cluster-60c0da7b.us-east-1.docdb.amazonaws.com",
    "Engine": "docdb",
    "EngineVersion": "5.0.0",
    "HostedZoneId": null,
    "IOOptimizedNextAllowedModificationTime": null,
    "KmsKeyId": null,
    "LatestRestorableTime": null,
    "MasterUserSecret": null,
    "MasterUsername": null,
    "MultiAZ": null,
    "NetworkType": null,
    "PercentProgress": null,
    "Port": 27017,
    "PreferredBackupWindow": "07:00-07:30",
    "PreferredMaintenanceWindow": "mon:09:00-mon:09:30",
    "ReadReplicaIdentifiers": null,
    "ReaderEndpoint": "test-docdb-renamed-cluster.cluster-ro-2a0a5fe6.us-east-1.docdb.amazonaws.com",
    "ReplicationSourceIdentifier": null,
    "ServerlessV2ScalingConfiguration": null,
    "Status": "available",
    "StorageEncrypted": false,
    "StorageType": null,
    "VpcSecurityGroups": null
  },
  "cluster_host": "test-docdb-renamed-cluster",
  "instance": {
    "AutoMinorVersionUpgrade": null,
    "AvailabilityZone": null,
    "BackupRetentionPeriod": null,
    "CACertificateIdentifier": null,
    "CertificateDetails": null,
    "CopyTagsToSnapshot": null,
    "DBClusterIdentifier": "test-docdb-renamed-cluster",
    "DBInstanceArn": "arn:aws:rds:us-east-1:000000000000:db:test-docdb-renamed-instance",
    "DBInstanceClass": "db.r5.large",
    "DBInstanceIdentifier": "test-docdb-renamed-instance",
    "DBInstanceStatus": "available",
    "DBSubnetGroup": null,
    "DbiResourceId": null,
    "EnabledCloudwatchLogsExports": null,
    "Endpoint": {
      "Address": "test-docdb-renamed-instance.c673cf80.us-east-1.docdb.amazonaws.com",
      "HostedZoneId": null,
      "Port": 27017
    },
    "Engine": "docdb",
    "EngineVersion": "5.0.0",
    "InstanceCreateTime": "2026-12-29T02:13:12.255Z",
    "KmsKeyId": null,
    "LatestRestorableTime": null,
    "PendingModifiedValues": null,
    "PerformanceInsightsEnabled": null,
    "PerformanceInsightsKMSKeyId": null,
    "PreferredBackupWindow": null,
    "PreferredMaintenanceWindow": null,
    "PromotionTier": null,
    "PubliclyAccessible": null,
    "StatusInfos": null,
    "StorageEncrypted": null,
    "VpcSecurityGroups": null
  },
  "instance_host": "test-docdb-renamed-instance",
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
    "Message": "DB cluster not found: test-docdb-rename-cluster"
  },
  "old_instance": {
    "Code": "DBInstanceNotFound",
    "HTTPStatus": 404,
    "Message": "DB instance not found: test-docdb-rename-instance"
  },
  "reader_host": "test-docdb-renamed-cluster",
  "taken_cluster": {
    "Code": "DBClusterAlreadyExistsFault",
    "HTTPStatus": 400,
    "Message": "DB cluster already exists: test-docdb-rename-other-cluster"
  },
  "taken_instance": {
    "Code": "DBInstanceAlreadyExists",
    "HTTPStatus": 400,
    "Message": "DB instance already exists: test-docdb-rename-other-instance"
  }
}