{
  "AmiType": "WINDOWS_CORE_2022_x86_64",
  "CapacityType": "ON_DEMAND",
  "ClusterName": "eks-nodegroups",
  "CreatedAt": "2027-01-02T17:01:06.542Z",
  "DiskSize": 50,
  "Health": {
    "Issues": null
  },
  "InstanceTypes": [
    "t3.medium"
  ],
  "Labels": null,
  "LaunchTemplate": null,
  "ModifiedAt": "2027-01-02T17:01:06.542Z",
  "NodeRepairConfig": null,
  "NodeRole": "arn:aws:iam::123456789012:role/eks-node-role",
  "NodegroupArn": "arn:aws:eks:us-east-1:000000000000:nodegroup/eks-nodegroups/windows/a5efbebe",
  "NodegroupName": "windows",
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
    "subnet-6e4ed4a09a67f53a6"
  ],
  "Tags": null,
  "Taints": null,
  "UpdateConfig": null,
  "Version": "1.33"
}