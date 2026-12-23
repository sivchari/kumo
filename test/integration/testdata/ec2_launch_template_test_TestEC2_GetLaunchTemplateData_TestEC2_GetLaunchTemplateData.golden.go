{
  "LaunchTemplateData": {
    "BlockDeviceMappings": [
      {
        "DeviceName": "/dev/xvda",
        "Ebs": {
          "DeleteOnTermination": true,
          "EbsCardIndex": null,
          "Encrypted": null,
          "Iops": null,
          "KmsKeyId": null,
          "SnapshotId": null,
          "Throughput": null,
          "VolumeInitializationRate": null,
          "VolumeSize": null,
          "VolumeType": ""
        },
        "NoDevice": null,
        "VirtualName": null
      }
    ],
    "CapacityReservationSpecification": null,
    "CpuOptions": {
      "AmdSevSnp": "",
      "CoreCount": 1,
      "ThreadsPerCore": 2
    },
    "CreditSpecification": {
      "CpuCredits": "unlimited"
    },
    "DisableApiStop": false,
    "DisableApiTermination": false,
    "EbsOptimized": true,
    "ElasticGpuSpecifications": null,
    "ElasticInferenceAccelerators": null,
    "EnclaveOptions": {
      "Enabled": false
    },
    "HibernationOptions": {
      "Configured": false
    },
    "IamInstanceProfile": null,
    "ImageId": "ami-get-data",
    "InstanceInitiatedShutdownBehavior": "stop",
    "InstanceMarketOptions": null,
    "InstanceRequirements": null,
    "InstanceType": "t3.micro",
    "KernelId": null,
    "KeyName": "key",
    "LicenseSpecifications": null,
    "MaintenanceOptions": null,
    "MetadataOptions": {
      "HttpEndpoint": "enabled",
      "HttpProtocolIpv6": "disabled",
      "HttpPutResponseHopLimit": 1,
      "HttpTokens": "optional",
      "InstanceMetadataTags": "disabled",
      "State": ""
    },
    "Monitoring": {
      "Enabled": true
    },
    "NetworkInterfaces": null,
    "NetworkPerformanceOptions": null,
    "Operator": null,
    "Placement": {
      "Affinity": null,
      "AvailabilityZone": "us-east-1a",
      "AvailabilityZoneId": null,
      "GroupId": null,
      "GroupName": null,
      "HostId": null,
      "HostResourceGroupArn": null,
      "PartitionNumber": null,
      "SpreadDomain": null,
      "Tenancy": "default"
    },
    "PrivateDnsNameOptions": null,
    "RamDiskId": null,
    "SecurityGroupIds": null,
    "SecurityGroups": null,
    "TagSpecifications": null,
    "UserData": null
  },
  "ResultMetadata": {}
}