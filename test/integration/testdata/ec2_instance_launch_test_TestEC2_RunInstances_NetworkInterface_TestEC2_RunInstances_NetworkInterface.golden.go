{
  "Groups": null,
  "Instances": [
    {
      "AmiLaunchIndex": null,
      "Architecture": "x86_64",
      "BlockDeviceMappings": [
        {
          "DeviceName": "/dev/xvda",
          "Ebs": {
            "AssociatedResource": null,
            "AttachTime": "2026-12-21T05:51:59.421Z",
            "DeleteOnTermination": true,
            "EbsCardIndex": null,
            "Operator": null,
            "Status": "attached",
            "VolumeId": "vol-e8ac576b05a55fcf7",
            "VolumeOwnerId": null
          }
        }
      ],
      "BootMode": "",
      "CapacityBlockId": null,
      "CapacityReservationId": null,
      "CapacityReservationSpecification": {
        "CapacityReservationPreference": "open",
        "CapacityReservationTarget": null
      },
      "ClientToken": null,
      "CpuOptions": {
        "AmdSevSnp": "",
        "CoreCount": 1,
        "ThreadsPerCore": 2
      },
      "CurrentInstanceBootMode": "",
      "EbsOptimized": true,
      "ElasticGpuAssociations": null,
      "ElasticInferenceAcceleratorAssociations": null,
      "EnaSupport": true,
      "EnclaveOptions": {
        "Enabled": false
      },
      "HibernationOptions": {
        "Configured": false
      },
      "Hypervisor": "xen",
      "IamInstanceProfile": null,
      "ImageId": "ami-0a1b2c3d4e5f60001",
      "InstanceId": "i-d9a9dd5606a3d8fac",
      "InstanceLifecycle": "",
      "InstanceType": "t3.micro",
      "Ipv6Address": null,
      "KernelId": null,
      "KeyName": null,
      "LaunchTime": "2026-12-21T05:51:59.421Z",
      "Licenses": null,
      "MaintenanceOptions": {
        "AutoRecovery": "default",
        "RebootMigration": ""
      },
      "MetadataOptions": {
        "HttpEndpoint": "enabled",
        "HttpProtocolIpv6": "disabled",
        "HttpPutResponseHopLimit": 1,
        "HttpTokens": "optional",
        "InstanceMetadataTags": "disabled",
        "State": "applied"
      },
      "Monitoring": {
        "State": "disabled"
      },
      "NetworkInterfaces": null,
      "NetworkPerformanceOptions": null,
      "Operator": null,
      "OutpostArn": null,
      "Placement": {
        "Affinity": null,
        "AvailabilityZone": "us-east-1a",
        "AvailabilityZoneId": null,
        "GroupId": null,
        "GroupName": "",
        "HostId": null,
        "HostResourceGroupArn": null,
        "PartitionNumber": null,
        "SpreadDomain": null,
        "Tenancy": "default"
      },
      "Platform": "",
      "PlatformDetails": null,
      "PrivateDnsName": "ip-10-73-1-10.ec2.internal",
      "PrivateDnsNameOptions": {
        "EnableResourceNameDnsAAAARecord": false,
        "EnableResourceNameDnsARecord": false,
        "HostnameType": "ip-name"
      },
      "PrivateIpAddress": "10.73.1.10",
      "ProductCodes": null,
      "PublicDnsName": "ec2-52-224-198-112.compute-1.amazonaws.com",
      "PublicIpAddress": "52.224.198.112",
      "RamdiskId": null,
      "RootDeviceName": "/dev/xvda",
      "RootDeviceType": "ebs",
      "SecurityGroups": [
        {
          "GroupId": "sg-b7630a73-10ea-416",
          "GroupName": "default"
        }
      ],
      "SourceDestCheck": true,
      "SpotInstanceRequestId": null,
      "SriovNetSupport": "simple",
      "State": {
        "Code": 0,
        "Name": "pending"
      },
      "StateReason": null,
      "StateTransitionReason": null,
      "SubnetId": "subnet-4b4ddbf3-fa1b-465",
      "Tags": [],
      "TpmSupport": null,
      "UsageOperation": null,
      "UsageOperationUpdateTime": null,
      "VirtualizationType": "hvm",
      "VpcId": "vpc-1d42b27d-9c49-493"
    }
  ],
  "OwnerId": "000000000000",
  "RequesterId": null,
  "ReservationId": "r-9b1b6a0cf81bbbada",
  "ResultMetadata": {}
}