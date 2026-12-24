{
  "Groups": null,
  "Instances": [
    {
      "AmiLaunchIndex": null,
      "Architecture": "x86_64",
      "BlockDeviceMappings": [
        {
          "DeviceName": "/dev/sdf",
          "Ebs": {
            "AssociatedResource": null,
            "AttachTime": "2026-12-21T05:51:59.416Z",
            "DeleteOnTermination": false,
            "EbsCardIndex": null,
            "Operator": null,
            "Status": "attached",
            "VolumeId": "vol-a4ac83a5a4db8ae96",
            "VolumeOwnerId": null
          }
        },
        {
          "DeviceName": "/dev/xvda",
          "Ebs": {
            "AssociatedResource": null,
            "AttachTime": "2026-12-21T05:51:59.416Z",
            "DeleteOnTermination": true,
            "EbsCardIndex": null,
            "Operator": null,
            "Status": "attached",
            "VolumeId": "vol-016a3ff3eb2af3b7b",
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
        "ThreadsPerCore": 1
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
      "IamInstanceProfile": {
        "Arn": "arn:aws:iam::000000000000:instance-profile/tf-launch-profile",
        "Id": "AIPA3D75190657E5F8610"
      },
      "ImageId": "ami-0a1b2c3d4e5f60001",
      "InstanceId": "i-871509781d21790bb",
      "InstanceLifecycle": "",
      "InstanceType": "t3.micro",
      "Ipv6Address": null,
      "KernelId": null,
      "KeyName": null,
      "LaunchTime": "2026-12-21T05:51:59.416Z",
      "Licenses": null,
      "MaintenanceOptions": {
        "AutoRecovery": "default",
        "RebootMigration": ""
      },
      "MetadataOptions": {
        "HttpEndpoint": "enabled",
        "HttpProtocolIpv6": "disabled",
        "HttpPutResponseHopLimit": 2,
        "HttpTokens": "required",
        "InstanceMetadataTags": "enabled",
        "State": "applied"
      },
      "Monitoring": {
        "State": "enabled"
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
      "PrivateDnsName": "ip-10-72-1-50.ec2.internal",
      "PrivateDnsNameOptions": {
        "EnableResourceNameDnsAAAARecord": false,
        "EnableResourceNameDnsARecord": false,
        "HostnameType": "ip-name"
      },
      "PrivateIpAddress": "10.72.1.50",
      "ProductCodes": null,
      "PublicDnsName": "",
      "PublicIpAddress": null,
      "RamdiskId": null,
      "RootDeviceName": "/dev/xvda",
      "RootDeviceType": "ebs",
      "SecurityGroups": [
        {
          "GroupId": "sg-4750da74-d7d0-4f1",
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
      "SubnetId": "subnet-d0f1e986-2157-470",
      "Tags": [
        {
          "Key": "Name",
          "Value": "tf-launch"
        },
        {
          "Key": "Env",
          "Value": "test"
        }
      ],
      "TpmSupport": null,
      "UsageOperation": null,
      "UsageOperationUpdateTime": null,
      "VirtualizationType": "hvm",
      "VpcId": "vpc-623ffcd5-4908-4a8"
    }
  ],
  "OwnerId": "000000000000",
  "RequesterId": null,
  "ReservationId": "r-9c4b3a6e144b32942",
  "ResultMetadata": {}
}