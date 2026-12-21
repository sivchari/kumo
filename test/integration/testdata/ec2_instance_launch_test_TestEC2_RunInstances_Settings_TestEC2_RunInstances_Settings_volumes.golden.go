{
  "NextToken": null,
  "Volumes": [
    {
      "Attachments": [
        {
          "AssociatedResource": null,
          "AttachTime": "2026-12-21T05:51:59.416Z",
          "DeleteOnTermination": true,
          "Device": "/dev/xvda",
          "EbsCardIndex": null,
          "InstanceId": "i-871509781d21790bb",
          "InstanceOwningService": null,
          "State": "attached",
          "VolumeId": "vol-016a3ff3eb2af3b7b"
        }
      ],
      "AvailabilityZone": "us-east-1a",
      "AvailabilityZoneId": null,
      "CreateTime": "2026-12-21T05:51:59.416Z",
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
      "VolumeId": "vol-016a3ff3eb2af3b7b",
      "VolumeInitializationRate": null,
      "VolumeType": "gp3"
    },
    {
      "Attachments": [
        {
          "AssociatedResource": null,
          "AttachTime": "2026-12-21T05:51:59.416Z",
          "DeleteOnTermination": false,
          "Device": "/dev/sdf",
          "EbsCardIndex": null,
          "InstanceId": "i-871509781d21790bb",
          "InstanceOwningService": null,
          "State": "attached",
          "VolumeId": "vol-a4ac83a5a4db8ae96"
        }
      ],
      "AvailabilityZone": "us-east-1a",
      "AvailabilityZoneId": null,
      "CreateTime": "2026-12-21T05:51:59.416Z",
      "Encrypted": false,
      "FastRestored": null,
      "Iops": 3000,
      "KmsKeyId": null,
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
      "VolumeId": "vol-a4ac83a5a4db8ae96",
      "VolumeInitializationRate": null,
      "VolumeType": "gp3"
    }
  ],
  "ResultMetadata": {}
}