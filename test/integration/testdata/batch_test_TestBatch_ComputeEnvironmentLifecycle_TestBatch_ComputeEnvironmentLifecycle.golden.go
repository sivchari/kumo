{
  "afterDelete": null,
  "created": {
    "ComputeEnvironmentArn": "arn:aws:batch:us-east-1:000000000000:compute-environment/batch-ce-full",
    "ComputeEnvironmentName": "batch-ce-full",
    "ResultMetadata": {}
  },
  "described": [
    {
      "ComputeEnvironmentArn": "arn:aws:batch:us-east-1:000000000000:compute-environment/batch-ce-full",
      "ComputeEnvironmentName": "batch-ce-full",
      "ComputeResources": {
        "MaxvCpus": 16,
        "Subnets": [
          "subnet-1",
          "subnet-2"
        ],
        "Type": "EC2",
        "AllocationStrategy": "",
        "BidPercentage": null,
        "DesiredvCpus": null,
        "Ec2Configuration": null,
        "Ec2KeyPair": null,
        "ImageId": null,
        "InstanceRole": "ecsInstanceRole",
        "InstanceTypes": [
          "optimal"
        ],
        "LaunchTemplate": null,
        "MinvCpus": 2,
        "PlacementGroup": null,
        "SecurityGroupIds": [
          "sg-1"
        ],
        "SpotIamFleetRole": null,
        "Tags": {
          "instance": "batch"
        }
      },
      "ContainerOrchestrationType": "",
      "Context": null,
      "EcsClusterArn": null,
      "EksConfiguration": {
        "EksClusterArn": "arn:aws:eks:us-east-1:000000000000:cluster/batch",
        "KubernetesNamespace": "jobs"
      },
      "ServiceRole": "arn:aws:iam::000000000000:role/batch",
      "State": "ENABLED",
      "Status": "VALID",
      "StatusReason": null,
      "Tags": {
        "team": "data"
      },
      "Type": "MANAGED",
      "UnmanagedvCpus": null,
      "UpdatePolicy": null,
      "Uuid": "86452313-5b9c-4046-8319-193ac6000298"
    },
    {
      "ComputeEnvironmentArn": "arn:aws:batch:us-east-1:000000000000:compute-environment/batch-ce-plain",
      "ComputeEnvironmentName": "batch-ce-plain",
      "ComputeResources": null,
      "ContainerOrchestrationType": "",
      "Context": null,
      "EcsClusterArn": null,
      "EksConfiguration": null,
      "ServiceRole": "arn:aws:iam::000000000000:role/batch",
      "State": "ENABLED",
      "Status": "VALID",
      "StatusReason": null,
      "Tags": null,
      "Type": "UNMANAGED",
      "UnmanagedvCpus": null,
      "UpdatePolicy": null,
      "Uuid": "a55bb2fc-2528-45b8-b623-c59937e5d3b3"
    }
  ],
  "duplicate": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "Compute environment batch-ce-plain already exists"
  },
  "missing": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "Compute environment batch-ce-full not found"
  },
  "unnamed": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "computeEnvironmentName is required"
  }
}