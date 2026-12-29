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
      "AutoMinorVersionUpgrade": true,
      "AutomaticRestartTime": null,
      "AutomationMode": "",
      "AvailabilityZone": "us-east-1a",
      "AwsBackupRecoveryPointArn": null,
      "BackupRetentionPeriod": 1,
      "BackupTarget": null,
      "CACertificateIdentifier": null,
      "CertificateDetails": null,
      "CharacterSetName": null,
      "CopyTagsToSnapshot": false,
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
            "SubnetIdentifier": "subnet-ad032534-2045-4a5",
            "SubnetOutpost": null,
            "SubnetStatus": "Active"
          },
          {
            "SubnetAvailabilityZone": {
              "Name": "us-east-1b"
            },
            "SubnetIdentifier": "subnet-5b258ec6-4232-4bc",
            "SubnetOutpost": null,
            "SubnetStatus": "Active"
          }
        ],
        "SupportedNetworkTypes": [
          "IPV4"
        ],
        "VpcId": "vpc-5c0b4b09-6282-44c"
      },
      "DBSystemId": null,
      "DatabaseInsightsMode": "",
      "DbInstancePort": null,
      "DbiResourceId": "db-792FE292058B46BD8E3C6DD4B3",
      "DedicatedLogVolume": false,
      "DeletionProtection": false,
      "DomainMemberships": null,
      "EnabledCloudwatchLogsExports": null,
      "Endpoint": {
        "Address": "test-subnet-group-linkage-instance.7939a718.us-east-1.rds.amazonaws.com",
        "HostedZoneId": null,
        "Port": 3306
      },
      "Engine": "mysql",
      "EngineLifecycleSupport": "open-source-rds-extended-support",
      "EngineVersion": null,
      "EnhancedMonitoringResourceArn": null,
      "IAMDatabaseAuthenticationEnabled": false,
      "InstanceCreateTime": "2026-12-29T02:04:18.939Z",
      "Iops": null,
      "IsStorageConfigUpgradeAvailable": null,
      "KmsKeyId": null,
      "LatestRestorableTime": null,
      "LicenseModel": "general-public-license",
      "ListenerEndpoint": null,
      "MasterUserSecret": null,
      "MasterUsername": null,
      "MaxAllocatedStorage": null,
      "MonitoringInterval": 0,
      "MonitoringRoleArn": null,
      "MultiAZ": false,
      "MultiTenant": null,
      "NcharCharacterSetName": null,
      "NetworkType": null,
      "OptionGroupMemberships": null,
      "PendingModifiedValues": null,
      "PercentProgress": null,
      "PerformanceInsightsEnabled": false,
      "PerformanceInsightsKMSKeyId": null,
      "PerformanceInsightsRetentionPeriod": null,
      "PreferredBackupWindow": "07:00-07:30",
      "PreferredMaintenanceWindow": "mon:09:00-mon:09:30",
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
      "StorageType": "gp3",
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