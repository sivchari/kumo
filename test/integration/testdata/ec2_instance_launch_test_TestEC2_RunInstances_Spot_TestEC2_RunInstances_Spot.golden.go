{
  "NextToken": null,
  "Reservations": [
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
                "AttachTime": "2026-12-24T04:52:11.519Z",
                "DeleteOnTermination": true,
                "EbsCardIndex": null,
                "Operator": null,
                "Status": "attached",
                "VolumeId": "vol-941052b4869f301d5",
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
          "ImageId": "ami-12345678",
          "InstanceId": "i-9b64f7afeba34b197",
          "InstanceLifecycle": "spot",
          "InstanceType": "t3.micro",
          "Ipv6Address": null,
          "KernelId": null,
          "KeyName": null,
          "LaunchTime": "2026-12-24T04:52:11.519Z",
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
          "PrivateDnsName": "ip-10-0-88-68.ec2.internal",
          "PrivateDnsNameOptions": {
            "EnableResourceNameDnsAAAARecord": false,
            "EnableResourceNameDnsARecord": false,
            "HostnameType": "ip-name"
          },
          "PrivateIpAddress": "10.0.88.68",
          "ProductCodes": null,
          "PublicDnsName": "",
          "PublicIpAddress": null,
          "RamdiskId": null,
          "RootDeviceName": "/dev/xvda",
          "RootDeviceType": "ebs",
          "SecurityGroups": [],
          "SourceDestCheck": true,
          "SpotInstanceRequestId": null,
          "SriovNetSupport": null,
          "State": {
            "Code": 16,
            "Name": "running"
          },
          "StateReason": null,
          "StateTransitionReason": null,
          "SubnetId": null,
          "Tags": [],
          "TpmSupport": null,
          "UsageOperation": null,
          "UsageOperationUpdateTime": null,
          "VirtualizationType": "hvm",
          "VpcId": null
        }
      ],
      "OwnerId": "000000000000",
      "RequesterId": null,
      "ReservationId": "r-5a978a37a28b202c9"
    }
  ],
  "ResultMetadata": {}
}