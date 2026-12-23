{
  "LaunchTemplateVersions": [
    {
      "CreateTime": "2026-12-23T07:54:31.332Z",
      "CreatedBy": "arn:aws:iam::000000000000:root",
      "DefaultVersion": true,
      "LaunchTemplateData": {
        "BlockDeviceMappings": [
          {
            "DeviceName": "/dev/xvda",
            "Ebs": {
              "DeleteOnTermination": false,
              "EbsCardIndex": null,
              "Encrypted": true,
              "Iops": 4000,
              "KmsKeyId": null,
              "SnapshotId": null,
              "Throughput": 200,
              "VolumeInitializationRate": null,
              "VolumeSize": 20,
              "VolumeType": "gp3"
            },
            "NoDevice": null,
            "VirtualName": null
          },
          {
            "DeviceName": "/dev/sdf",
            "Ebs": null,
            "NoDevice": "",
            "VirtualName": null
          }
        ],
        "CapacityReservationSpecification": null,
        "CpuOptions": null,
        "CreditSpecification": {
          "CpuCredits": "unlimited"
        },
        "DisableApiStop": false,
        "DisableApiTermination": true,
        "EbsOptimized": true,
        "ElasticGpuSpecifications": null,
        "ElasticInferenceAccelerators": null,
        "EnclaveOptions": null,
        "HibernationOptions": null,
        "IamInstanceProfile": {
          "Arn": null,
          "Name": "web"
        },
        "ImageId": "resolve:ssm:/golden/ami",
        "InstanceInitiatedShutdownBehavior": "",
        "InstanceMarketOptions": null,
        "InstanceRequirements": null,
        "InstanceType": "",
        "KernelId": "aki-1",
        "KeyName": null,
        "LicenseSpecifications": [
          {
            "LicenseConfigurationArn": "arn:aws:license-manager:us-east-1:000000000000:license-configuration:lic-1"
          }
        ],
        "MaintenanceOptions": null,
        "MetadataOptions": {
          "HttpEndpoint": "",
          "HttpProtocolIpv6": "",
          "HttpPutResponseHopLimit": 2,
          "HttpTokens": "required",
          "InstanceMetadataTags": "",
          "State": ""
        },
        "Monitoring": {
          "Enabled": true
        },
        "NetworkInterfaces": [
          {
            "AssociateCarrierIpAddress": null,
            "AssociatePublicIpAddress": false,
            "ConnectionTrackingSpecification": null,
            "DeleteOnTermination": null,
            "Description": null,
            "DeviceIndex": 0,
            "EnaQueueCount": null,
            "EnaSrdSpecification": null,
            "Groups": [
              "sg-3"
            ],
            "InterfaceType": null,
            "Ipv4PrefixCount": null,
            "Ipv4Prefixes": null,
            "Ipv6AddressCount": null,
            "Ipv6Addresses": [
              {
                "Ipv6Address": "2001:db8::1",
                "IsPrimaryIpv6": null
              }
            ],
            "Ipv6PrefixCount": null,
            "Ipv6Prefixes": null,
            "NetworkCardIndex": null,
            "NetworkInterfaceId": null,
            "PrimaryIpv6": null,
            "PrivateIpAddress": null,
            "PrivateIpAddresses": [
              {
                "Primary": true,
                "PrivateIpAddress": "10.0.0.10"
              }
            ],
            "SecondaryPrivateIpAddressCount": null,
            "SubnetId": "subnet-1"
          }
        ],
        "NetworkPerformanceOptions": null,
        "Operator": null,
        "Placement": {
          "Affinity": null,
          "AvailabilityZone": null,
          "AvailabilityZoneId": null,
          "GroupId": null,
          "GroupName": "group",
          "HostId": null,
          "HostResourceGroupArn": null,
          "PartitionNumber": 2,
          "SpreadDomain": null,
          "Tenancy": "default"
        },
        "PrivateDnsNameOptions": null,
        "RamDiskId": "ari-1",
        "SecurityGroupIds": [
          "sg-1",
          "sg-2"
        ],
        "SecurityGroups": [
          "web"
        ],
        "TagSpecifications": [
          {
            "ResourceType": "instance",
            "Tags": [
              {
                "Key": "Name",
                "Value": "web"
              }
            ]
          }
        ],
        "UserData": "IyEvYmluL3NoCg=="
      },
      "LaunchTemplateId": "lt-3148a17037b88db93",
      "LaunchTemplateName": "it-lt-data",
      "Operator": null,
      "VersionDescription": null,
      "VersionNumber": 1
    }
  ],
  "NextToken": null,
  "ResultMetadata": {}
}