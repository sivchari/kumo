{
  "AmiType": "BOTTLEROCKET_x86_64",
  "CapacityType": "SPOT",
  "ClusterName": "eks-nodegroups",
  "CreatedAt": "2027-01-02T16:14:05.977Z",
  "DiskSize": 80,
  "Health": {
    "Issues": null
  },
  "InstanceTypes": [
    "m5.large",
    "m5a.large"
  ],
  "Labels": {
    "pool": "batch"
  },
  "LaunchTemplate": null,
  "ModifiedAt": "2027-01-02T16:14:05.977Z",
  "NodeRepairConfig": null,
  "NodeRole": "arn:aws:iam::123456789012:role/eks-node-role",
  "NodegroupArn": "arn:aws:eks:us-east-1:000000000000:nodegroup/eks-nodegroups/custom/854b418d",
  "NodegroupName": "custom",
  "ReleaseVersion": "1.33-20231116",
  "RemoteAccess": {
    "Ec2SshKey": "ops",
    "SourceSecurityGroups": [
      "sg-33333333"
    ]
  },
  "Resources": {
    "AutoScalingGroups": [
      {
        "Name": null
      }
    ],
    "RemoteAccessSecurityGroup": null
  },
  "ScalingConfig": {
    "DesiredSize": 3,
    "MaxSize": 6,
    "MinSize": 2
  },
  "Status": "ACTIVE",
  "Subnets": [
    "subnet-22222222",
    "subnet-11111111"
  ],
  "Tags": {
    "team": "data"
  },
  "Taints": [
    {
      "Effect": "NO_SCHEDULE",
      "Key": "dedicated",
      "Value": "batch"
    }
  ],
  "UpdateConfig": {
    "MaxUnavailable": 2,
    "MaxUnavailablePercentage": null,
    "UpdateStrategy": ""
  },
  "Version": "1.33"
}