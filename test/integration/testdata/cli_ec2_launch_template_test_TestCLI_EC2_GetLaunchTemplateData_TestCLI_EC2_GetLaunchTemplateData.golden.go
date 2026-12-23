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
      "NestedVirtualization": "",
      "ThreadsPerCore": 1
    },
    "CreditSpecification": {
      "CpuCredits": "standard"
    },
    "DisableApiStop": false,
    "DisableApiTermination": false,
    "EbsOptimized": false,
    "ElasticGpuSpecifications": null,
    "ElasticInferenceAccelerators": null,
    "EnclaveOptions": {
      "Enabled": false
    },
    "HibernationOptions": {
      "Configured": false
    },
    "IamInstanceProfile": null,
    "ImageId": "ami-12345678",
    "InstanceInitiatedShutdownBehavior": "stop",
    "InstanceMarketOptions": null,
    "InstanceRequirements": null,
    "InstanceType": "t2.micro",
    "KernelId": null,
    "KeyName": null,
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
      "Enabled": false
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
    "SecondaryInterfaces": null,
    "SecurityGroupIds": null,
    "SecurityGroups": null,
    "TagSpecifications": null,
    "UserData": null
  },
  "ResultMetadata": {}
}