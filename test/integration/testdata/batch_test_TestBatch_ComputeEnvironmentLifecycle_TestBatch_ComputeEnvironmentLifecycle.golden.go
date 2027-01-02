{
  "afterDelete": null,
  "created": {
    "ComputeEnvironmentArn": "arn:aws:batch:us-east-1:000000000000:compute-environment/batch-ce-full",
    "ComputeEnvironmentName": "batch-ce-full",
    "ResultMetadata": {}
  },
  "deleteEnabled": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "Cannot delete, compute environment arn:aws:batch:us-east-1:000000000000:compute-environment/batch-ce-plain is not DISABLED"
  },
  "deleteInQueue": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "Cannot delete, found existing JobQueue relationship"
  },
  "deleteMissing": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "arn:aws:batch:us-east-1:000000000000:compute-environment/batch-ce-full does not exist."
  },
  "described": [
    {
      "ComputeEnvironmentArn": "arn:aws:batch:us-east-1:000000000000:compute-environment/batch-ce-fargate",
      "ComputeEnvironmentName": "batch-ce-fargate",
      "ComputeResources": {
        "MaxvCpus": 4,
        "Subnets": [
          "subnet-1"
        ],
        "Type": "FARGATE",
        "AllocationStrategy": "",
        "BidPercentage": null,
        "DesiredvCpus": null,
        "Ec2Configuration": null,
        "Ec2KeyPair": null,
        "ImageId": null,
        "InstanceRole": null,
        "InstanceTypes": null,
        "LaunchTemplate": null,
        "MinvCpus": null,
        "PlacementGroup": null,
        "SecurityGroupIds": null,
        "SpotIamFleetRole": null,
        "Tags": null
      },
      "ContainerOrchestrationType": "EKS",
      "Context": null,
      "EcsClusterArn": null,
      "EksConfiguration": {
        "EksClusterArn": "arn:aws:eks:us-east-1:000000000000:cluster/batch",
        "KubernetesNamespace": "jobs"
      },
      "ServiceRole": null,
      "State": "DISABLED",
      "Status": "VALID",
      "StatusReason": null,
      "Tags": null,
      "Type": "MANAGED",
      "UnmanagedvCpus": null,
      "UpdatePolicy": null,
      "Uuid": "generated"
    },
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
        "DesiredvCpus": 0,
        "Ec2Configuration": null,
        "Ec2KeyPair": "key",
        "ImageId": "ami-1",
        "InstanceRole": "ecsInstanceRole",
        "InstanceTypes": [
          "optimal"
        ],
        "LaunchTemplate": {
          "LaunchTemplateId": null,
          "LaunchTemplateName": "template",
          "Overrides": [
            {
              "LaunchTemplateId": null,
              "LaunchTemplateName": "override",
              "TargetInstanceTypes": [
                "m6i"
              ],
              "UserdataType": "",
              "Version": null
            }
          ],
          "UserdataType": "EKS_NODEADM",
          "Version": null
        },
        "MinvCpus": 0,
        "PlacementGroup": null,
        "SecurityGroupIds": [
          "sg-1"
        ],
        "SpotIamFleetRole": null,
        "Tags": {
          "instance": "batch"
        }
      },
      "ContainerOrchestrationType": "ECS",
      "Context": "context",
      "EcsClusterArn": "generated",
      "EksConfiguration": null,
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
      "Uuid": "generated"
    },
    {
      "ComputeEnvironmentArn": "arn:aws:batch:us-east-1:000000000000:compute-environment/batch-ce-plain",
      "ComputeEnvironmentName": "batch-ce-plain",
      "ComputeResources": null,
      "ContainerOrchestrationType": "ECS",
      "Context": null,
      "EcsClusterArn": "generated",
      "EksConfiguration": null,
      "ServiceRole": "arn:aws:iam::000000000000:role/batch",
      "State": "ENABLED",
      "Status": "VALID",
      "StatusReason": null,
      "Tags": null,
      "Type": "UNMANAGED",
      "UnmanagedvCpus": 0,
      "UpdatePolicy": null,
      "Uuid": "generated"
    }
  ],
  "disabled": [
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
        "DesiredvCpus": 0,
        "Ec2Configuration": null,
        "Ec2KeyPair": "key",
        "ImageId": "ami-1",
        "InstanceRole": "ecsInstanceRole",
        "InstanceTypes": [
          "optimal"
        ],
        "LaunchTemplate": {
          "LaunchTemplateId": null,
          "LaunchTemplateName": "template",
          "Overrides": [
            {
              "LaunchTemplateId": null,
              "LaunchTemplateName": "override",
              "TargetInstanceTypes": [
                "m6i"
              ],
              "UserdataType": "",
              "Version": null
            }
          ],
          "UserdataType": "EKS_NODEADM",
          "Version": null
        },
        "MinvCpus": 0,
        "PlacementGroup": null,
        "SecurityGroupIds": [
          "sg-1"
        ],
        "SpotIamFleetRole": null,
        "Tags": {
          "instance": "batch"
        }
      },
      "ContainerOrchestrationType": "ECS",
      "Context": "context",
      "EcsClusterArn": "generated",
      "EksConfiguration": null,
      "ServiceRole": "arn:aws:iam::000000000000:role/batch",
      "State": "DISABLED",
      "Status": "VALID",
      "StatusReason": null,
      "Tags": {
        "team": "data"
      },
      "Type": "MANAGED",
      "UnmanagedvCpus": null,
      "UpdatePolicy": null,
      "Uuid": "generated"
    }
  ],
  "duplicate": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "Compute environment batch-ce-plain already exists"
  },
  "reserved": [
    {
      "ComputeEnvironmentArn": "arn:aws:batch:us-east-1:000000000000:compute-environment/batch-ce-plain",
      "ComputeEnvironmentName": "batch-ce-plain",
      "ComputeResources": null,
      "ContainerOrchestrationType": "ECS",
      "Context": "new",
      "EcsClusterArn": "generated",
      "EksConfiguration": null,
      "ServiceRole": "arn:aws:iam::000000000000:role/batch",
      "State": "ENABLED",
      "Status": "VALID",
      "StatusReason": null,
      "Tags": null,
      "Type": "UNMANAGED",
      "UnmanagedvCpus": 8,
      "UpdatePolicy": null,
      "Uuid": "generated"
    }
  ],
  "reservedManaged": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "unmanagedvCpus is only supported for UNMANAGED compute environments"
  },
  "resources": [
    {
      "ComputeEnvironmentArn": "arn:aws:batch:us-east-1:000000000000:compute-environment/batch-ce-full",
      "ComputeEnvironmentName": "batch-ce-full",
      "ComputeResources": {
        "MaxvCpus": 32,
        "Subnets": [
          "subnet-1",
          "subnet-2"
        ],
        "Type": "EC2",
        "AllocationStrategy": "",
        "BidPercentage": null,
        "DesiredvCpus": 0,
        "Ec2Configuration": null,
        "Ec2KeyPair": null,
        "ImageId": "ami-1",
        "InstanceRole": "ecsInstanceRole",
        "InstanceTypes": [
          "optimal"
        ],
        "LaunchTemplate": {
          "LaunchTemplateId": null,
          "LaunchTemplateName": "next",
          "Overrides": null,
          "UserdataType": "",
          "Version": "2"
        },
        "MinvCpus": 2,
        "PlacementGroup": null,
        "SecurityGroupIds": [
          "sg-2"
        ],
        "SpotIamFleetRole": null,
        "Tags": {
          "instance": "batch"
        }
      },
      "ContainerOrchestrationType": "ECS",
      "Context": "context",
      "EcsClusterArn": "generated",
      "EksConfiguration": null,
      "ServiceRole": "arn:aws:iam::000000000000:role/other",
      "State": "DISABLED",
      "Status": "VALID",
      "StatusReason": null,
      "Tags": {
        "team": "data"
      },
      "Type": "MANAGED",
      "UnmanagedvCpus": null,
      "UpdatePolicy": {
        "JobExecutionTimeoutMinutes": 60,
        "TerminateJobsOnUpdate": false
      },
      "Uuid": "generated"
    }
  ],
  "unnamed": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "computeEnvironmentName is required"
  },
  "untemplated": [
    {
      "ComputeEnvironmentArn": "arn:aws:batch:us-east-1:000000000000:compute-environment/batch-ce-full",
      "ComputeEnvironmentName": "batch-ce-full",
      "ComputeResources": {
        "MaxvCpus": 32,
        "Subnets": [
          "subnet-1",
          "subnet-2"
        ],
        "Type": "EC2",
        "AllocationStrategy": "",
        "BidPercentage": null,
        "DesiredvCpus": 0,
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
          "sg-2"
        ],
        "SpotIamFleetRole": null,
        "Tags": {
          "instance": "batch"
        }
      },
      "ContainerOrchestrationType": "ECS",
      "Context": "context",
      "EcsClusterArn": "generated",
      "EksConfiguration": null,
      "ServiceRole": "arn:aws:iam::000000000000:role/other",
      "State": "DISABLED",
      "Status": "VALID",
      "StatusReason": null,
      "Tags": {
        "team": "data"
      },
      "Type": "MANAGED",
      "UnmanagedvCpus": null,
      "UpdatePolicy": {
        "JobExecutionTimeoutMinutes": 60,
        "TerminateJobsOnUpdate": false
      },
      "Uuid": "generated"
    }
  ],
  "updateMissing": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "arn:aws:batch:us-east-1:000000000000:compute-environment/batch-ce-full does not exist."
  },
  "updated": {
    "ComputeEnvironmentArn": "arn:aws:batch:us-east-1:000000000000:compute-environment/batch-ce-full",
    "ComputeEnvironmentName": "batch-ce-full",
    "ResultMetadata": {}
  }
}