{
  "AmiType": "BOTTLEROCKET_x86_64",
  "CapacityType": "SPOT",
  "ClusterName": "eks-nodegroups",
  "CreatedAt": "2027-01-02T17:01:06.539Z",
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
  "ModifiedAt": "2027-01-02T17:01:06.539Z",
  "NodeRepairConfig": {
    "Enabled": true,
    "MaxParallelNodesRepairedCount": 2,
    "MaxParallelNodesRepairedPercentage": null,
    "MaxUnhealthyNodeThresholdCount": null,
    "MaxUnhealthyNodeThresholdPercentage": null,
    "NodeRepairConfigOverrides": null
  },
  "NodeRole": "arn:aws:iam::123456789012:role/eks-node-role",
  "NodegroupArn": "arn:aws:eks:us-east-1:000000000000:nodegroup/eks-nodegroups/custom/aef2d302",
  "NodegroupName": "custom",
  "ReleaseVersion": "1.20.0-abcdef12",
  "RemoteAccess": {
    "Ec2SshKey": "ops",
    "SourceSecurityGroups": [
      "sg-36f67921e9cefef42"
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
    "subnet-be23305c8f2eaa29c",
    "subnet-6e4ed4a09a67f53a6"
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