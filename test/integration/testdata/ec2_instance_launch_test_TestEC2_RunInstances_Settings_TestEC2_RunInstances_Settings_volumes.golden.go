{
  "NextToken": null,
  "Volumes": [
    {
      "Attachments": [
        {
          "AssociatedResource": null,
          "AttachTime": "2026-12-28T21:48:12.45Z",
          "DeleteOnTermination": true,
          "Device": "/dev/xvda",
          "EbsCardIndex": null,
          "InstanceId": "i-f277c8aa16ffce7c4",
          "InstanceOwningService": null,
          "State": "attached",
          "VolumeId": "vol-52d62a096ebfb5408"
        }
      ],
      "AvailabilityZone": "us-east-1a",
      "AvailabilityZoneId": null,
      "CreateTime": "2026-12-28T21:48:12.45Z",
      "Encrypted": false,
      "FastRestored": null,
      "Iops": 4000,
      "KmsKeyId": null,
      "MultiAttachEnabled": false,
      "Operator": null,
      "OutpostArn": null,
      "Size": 30,
      "SnapshotId": "snap-0a1b2c3d4e5f60001",
      "SourceVolumeId": null,
      "SseType": "",
      "State": "in-use",
      "Tags": [
        {
          "Key": "Name",
          "Value": "tf-launch-volume"
        }
      ],
      "Throughput": 250,
      "VolumeId": "vol-52d62a096ebfb5408",
      "VolumeInitializationRate": null,
      "VolumeType": "gp3"
    },
    {
      "Attachments": [
        {
          "AssociatedResource": null,
          "AttachTime": "2026-12-28T21:48:12.45Z",
          "DeleteOnTermination": false,
          "Device": "/dev/sdf",
          "EbsCardIndex": null,
          "InstanceId": "i-f277c8aa16ffce7c4",
          "InstanceOwningService": null,
          "State": "attached",
          "VolumeId": "vol-93ccc153f2b8ca522"
        }
      ],
      "AvailabilityZone": "us-east-1a",
      "AvailabilityZoneId": null,
      "CreateTime": "2026-12-28T21:48:12.45Z",
      "Encrypted": true,
      "FastRestored": null,
      "Iops": 3000,
      "KmsKeyId": "arn:aws:kms:us-east-1:000000000000:alias/aws/ebs",
      "MultiAttachEnabled": false,
      "Operator": null,
      "OutpostArn": null,
      "Size": 10,
      "SnapshotId": "",
      "SourceVolumeId": null,
      "SseType": "",
      "State": "in-use",
      "Tags": [
        {
          "Key": "Name",
          "Value": "tf-launch-volume"
        }
      ],
      "Throughput": 125,
      "VolumeId": "vol-93ccc153f2b8ca522",
      "VolumeInitializationRate": null,
      "VolumeType": "gp3"
    }
  ],
  "ResultMetadata": {}
}