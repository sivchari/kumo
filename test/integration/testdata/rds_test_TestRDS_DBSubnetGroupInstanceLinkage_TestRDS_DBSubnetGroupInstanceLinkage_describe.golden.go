{
  "DBInstances": [
    {
      "ActivityStreamEngineNativeAuditFieldsIncluded": null,
      "ActivityStreamKinesisStreamName": null,
      "ActivityStreamKmsKeyId": null,
      "ActivityStreamMode": "",
      "ActivityStreamPolicyStatus": "",
      "ActivityStreamStatus": "",
      "AdditionalStorageVolumes": null,
      "AllocatedStorage": 20,
      "AssociatedRoles": null,
      "AutoMinorVersionUpgrade": null,
      "AutomaticRestartTime": null,
      "AutomationMode": "",
      "AvailabilityZone": "us-east-1a",
      "AwsBackupRecoveryPointArn": null,
      "BackupRetentionPeriod": 0,
      "BackupTarget": null,
      "CACertificateIdentifier": null,
      "CertificateDetails": null,
      "CharacterSetName": null,
      "CopyTagsToSnapshot": null,
      "CustomIamInstanceProfile": null,
      "CustomerOwnedIpEnabled": null,
      "DBClusterIdentifier": null,
      "DBInstanceArn": "arn:aws:rds:us-east-1:000000000000:db:test-subnet-group-linkage-instance",
      "DBInstanceAutomatedBackupsReplications": null,
      "DBInstanceClass": "db.t3.micro",
      "DBInstanceIdentifier": "test-subnet-group-linkage-instance",
      "DBInstanceStatus": "available",
      "DBName": null,
      "DBParameterGroups": null,
      "DBSecurityGroups": null,
      "DBSubnetGroup": {
        "DBSubnetGroupArn": "arn:aws:rds:us-east-1:000000000000:subgrp:test-subnet-group-linkage",
        "DBSubnetGroupDescription": "linkage",
        "DBSubnetGroupName": "test-subnet-group-linkage",
        "SubnetGroupStatus": "Complete",
        "Subnets": [
          {
            "SubnetAvailabilityZone": {
              "Name": "us-east-1a"
            },
            "SubnetIdentifier": "subnet-e70487ae-c913-448",
            "SubnetOutpost": null,
            "SubnetStatus": "Active"
          },
          {
            "SubnetAvailabilityZone": {
              "Name": "us-east-1b"
            },
            "SubnetIdentifier": "subnet-1a788b54-4a0b-4f8",
            "SubnetOutpost": null,
            "SubnetStatus": "Active"
          }
        ],
        "SupportedNetworkTypes": [
          "IPV4"
        ],
        "VpcId": "vpc-596eea6a-d5db-46d"
      },
      "DBSystemId": null,
      "DatabaseInsightsMode": "",
      "DbInstancePort": null,
      "DbiResourceId": null,
      "DedicatedLogVolume": null,
      "DeletionProtection": false,
      "DomainMemberships": null,
      "EnabledCloudwatchLogsExports": null,
      "Endpoint": {
        "Address": "test-subnet-group-linkage-instance.cf4846cb.us-east-1.rds.amazonaws.com",
        "HostedZoneId": null,
        "Port": 3306
      },
      "Engine": "mysql",
      "EngineLifecycleSupport": null,
      "EngineVersion": null,
      "EnhancedMonitoringResourceArn": null,
      "IAMDatabaseAuthenticationEnabled": null,
      "InstanceCreateTime": "2026-12-18T17:12:06.847Z",
      "Iops": null,
      "IsStorageConfigUpgradeAvailable": null,
      "KmsKeyId": null,
      "LatestRestorableTime": null,
      "LicenseModel": null,
      "ListenerEndpoint": null,
      "MasterUserSecret": null,
      "MasterUsername": null,
      "MaxAllocatedStorage": null,
      "MonitoringInterval": null,
      "MonitoringRoleArn": null,
      "MultiAZ": false,
      "MultiTenant": null,
      "NcharCharacterSetName": null,
      "NetworkType": null,
      "OptionGroupMemberships": null,
      "PendingModifiedValues": null,
      "PercentProgress": null,
      "PerformanceInsightsEnabled": null,
      "PerformanceInsightsKMSKeyId": null,
      "PerformanceInsightsRetentionPeriod": null,
      "PreferredBackupWindow": null,
      "PreferredMaintenanceWindow": null,
      "ProcessorFeatures": null,
      "PromotionTier": null,
      "PubliclyAccessible": false,
      "ReadReplicaDBClusterIdentifiers": null,
      "ReadReplicaDBInstanceIdentifiers": null,
      "ReadReplicaSourceDBClusterIdentifier": null,
      "ReadReplicaSourceDBInstanceIdentifier": null,
      "ReplicaMode": "",
      "ResumeFullAutomationModeTime": null,
      "SecondaryAvailabilityZone": null,
      "StatusInfos": null,
      "StorageEncrypted": false,
      "StorageThroughput": null,
      "StorageType": "gp2",
      "StorageVolumeStatus": null,
      "TagList": [
        {
          "Key": "build",
          "Value": "42"
        }
      ],
      "TdeCredentialArn": null,
      "Timezone": null,
      "UpgradeRolloutOrder": "",
      "VpcSecurityGroups": []
    }
  ],
  "Marker": null,
  "ResultMetadata": {}
}