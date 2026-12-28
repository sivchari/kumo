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
            "AttachTime": "2026-12-28T21:56:48.986Z",
            "DeleteOnTermination": true,
            "EbsCardIndex": null,
            "Operator": null,
            "Status": "attached",
            "VolumeId": "vol-58089eabb868159ad",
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
      "InstanceId": "i-9cef0a243d16eaf50",
      "InstanceLifecycle": "",
      "InstanceType": "t3.micro",
      "Ipv6Address": null,
      "KernelId": null,
      "KeyName": null,
      "LaunchTime": "2026-12-28T21:56:48.986Z",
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
      "PublicDnsName": "ec2-52-248-164-216.compute-1.amazonaws.com",
      "PublicIpAddress": "52.248.164.216",
      "RamdiskId": null,
      "RootDeviceName": "/dev/xvda",
      "RootDeviceType": "ebs",
      "SecurityGroups": [
        {
          "GroupId": "sg-2a668731-0bc9-453",
          "GroupName": "it-interface"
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
      "SubnetId": "subnet-301baf90-12f3-478",
      "Tags": [],
      "TpmSupport": null,
      "UsageOperation": null,
      "UsageOperationUpdateTime": null,
      "VirtualizationType": "hvm",
      "VpcId": "vpc-ab00d823-c6fd-4ad"
    }
  ],
  "OwnerId": "000000000000",
  "RequesterId": null,
  "ReservationId": "r-9f34a2f9e2ee6dd47",
  "ResultMetadata": {}
}