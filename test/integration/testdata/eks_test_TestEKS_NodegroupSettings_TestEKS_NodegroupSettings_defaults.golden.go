{
  "AmiType": "AL2_x86_64",
  "CapacityType": "ON_DEMAND",
  "ClusterName": "eks-nodegroups",
  "CreatedAt": "2027-01-02T16:14:05.979Z",
  "DiskSize": null,
  "Health": {
    "Issues": null
  },
  "InstanceTypes": [
    "t3.medium"
  ],
  "Labels": null,
  "LaunchTemplate": null,
  "ModifiedAt": "2027-01-02T16:14:05.979Z",
  "NodeRepairConfig": null,
  "NodeRole": "arn:aws:iam::123456789012:role/eks-node-role",
  "NodegroupArn": "arn:aws:eks:us-east-1:000000000000:nodegroup/eks-nodegroups/defaults/184150f8",
  "NodegroupName": "defaults",
  "ReleaseVersion": "1.33-20231116",
  "RemoteAccess": null,
  "Resources": {
    "AutoScalingGroups": [
      {
        "Name": null
      }
    ],
    "RemoteAccessSecurityGroup": null
  },
  "ScalingConfig": {
    "DesiredSize": 1,
    "MaxSize": 2,
    "MinSize": 1
  },
  "Status": "ACTIVE",
  "Subnets": [
    "subnet-11111111"
  ],
  "Tags": null,
  "Taints": null,
  "UpdateConfig": null,
  "Version": "1.33"
}