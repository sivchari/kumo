{
  "LaunchConfigurations": [
    {
      "CreatedTime": "2026-12-23T06:09:54.546Z",
      "ImageId": "ami-0123456789abcdef0",
      "InstanceType": "t3.micro",
      "LaunchConfigurationName": "asg-it-lc",
      "AssociatePublicIpAddress": null,
      "BlockDeviceMappings": [
        {
          "DeviceName": "/dev/xvda",
          "Ebs": {
            "DeleteOnTermination": null,
            "Encrypted": null,
            "Iops": null,
            "SnapshotId": null,
            "Throughput": null,
            "VolumeSize": 20,
            "VolumeType": "gp3"
          },
          "NoDevice": null,
          "VirtualName": null
        }
      ],
      "ClassicLinkVPCId": null,
      "ClassicLinkVPCSecurityGroups": null,
      "EbsOptimized": true,
      "IamInstanceProfile": "asg-profile",
      "InstanceMonitoring": {
        "Enabled": true
      },
      "KernelId": null,
      "KeyName": "asg-key",
      "LaunchConfigurationARN": "arn:aws:autoscaling:us-east-1:000000000000:launchConfiguration:c14d9d6f-d081-4ab3-9471-5344226be42e:launchConfigurationName/asg-it-lc",
      "MetadataOptions": {
        "HttpEndpoint": "",
        "HttpPutResponseHopLimit": null,
        "HttpTokens": "required"
      },
      "PlacementTenancy": null,
      "RamdiskId": null,
      "SecurityGroups": [
        "sg-12345678"
      ],
      "SpotPrice": null,
      "UserData": "IyEvYmluL3No"
    }
  ],
  "NextToken": null,
  "ResultMetadata": {}
}