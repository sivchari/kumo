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
            "AttachTime": "2026-12-28T21:48:12.45Z",
            "DeleteOnTermination": false,
            "EbsCardIndex": null,
            "Operator": null,
            "Status": "attached",
            "VolumeId": "vol-93ccc153f2b8ca522",
            "VolumeOwnerId": null
          }
        },
        {
          "DeviceName": "/dev/xvda",
          "Ebs": {
            "AssociatedResource": null,
            "AttachTime": "2026-12-28T21:48:12.45Z",
            "DeleteOnTermination": true,
            "EbsCardIndex": null,
            "Operator": null,
            "Status": "attached",
            "VolumeId": "vol-52d62a096ebfb5408",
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
        "Configured": true
      },
      "Hypervisor": "xen",
      "IamInstanceProfile": {
        "Arn": "arn:aws:iam::000000000000:instance-profile/tf-launch-profile",
        "Id": "AIPA3D75190657E5F8610"
      },
      "ImageId": "ami-0a1b2c3d4e5f60001",
      "InstanceId": "i-f277c8aa16ffce7c4",
      "InstanceLifecycle": "",
      "InstanceType": "t3.micro",
      "Ipv6Address": null,
      "KernelId": null,
      "KeyName": null,
      "LaunchTime": "2026-12-28T21:48:12.45Z",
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
        "Tenancy": "dedicated"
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
          "GroupId": "sg-0379e10e-d433-47e",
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
      "SubnetId": "subnet-4b49ccbc-1585-4ef",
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
      "VpcId": "vpc-37bec31b-3d44-472"
    }
  ],
  "OwnerId": "000000000000",
  "RequesterId": null,
  "ReservationId": "r-39011afeb0a66cc68",
  "ResultMetadata": {}
}