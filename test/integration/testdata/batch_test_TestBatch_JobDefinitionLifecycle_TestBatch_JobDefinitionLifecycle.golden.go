{
  "active": [
    "first:11 ACTIVE",
    "first:9 ACTIVE",
    "first:8 ACTIVE",
    "first:7 ACTIVE",
    "first:6 ACTIVE",
    "first:5 ACTIVE",
    "first:4 ACTIVE",
    "first:3 ACTIVE",
    "first:2 ACTIVE"
  ],
  "byID": [
    {
      "JobDefinitionArn": "arn:aws:batch:us-east-1:000000000000:job-definition/first:1",
      "JobDefinitionName": "first",
      "Revision": 1,
      "Type": "container",
      "ConsumableResourceProperties": {
        "ConsumableResourceList": [
          {
            "ConsumableResource": "licence",
            "Quantity": 2
          }
        ]
      },
      "ContainerOrchestrationType": "",
      "ContainerProperties": {
        "Command": [
          "echo",
          "Ref::input"
        ],
        "EnableExecuteCommand": true,
        "Environment": [
          {
            "Name": "STAGE",
            "Value": ""
          }
        ],
        "EphemeralStorage": {
          "SizeInGiB": 30
        },
        "ExecutionRoleArn": null,
        "FargatePlatformConfiguration": null,
        "Image": "busybox",
        "InstanceType": null,
        "JobRoleArn": null,
        "LinuxParameters": {
          "Devices": null,
          "InitProcessEnabled": null,
          "MaxSwap": 0,
          "SharedMemorySize": null,
          "Swappiness": 0,
          "Tmpfs": null
        },
        "LogConfiguration": null,
        "Memory": null,
        "MountPoints": null,
        "NetworkConfiguration": null,
        "Privileged": false,
        "ReadonlyRootFilesystem": null,
        "RepositoryCredentials": null,
        "ResourceRequirements": [
          {
            "Type": "VCPU",
            "Value": "1"
          },
          {
            "Type": "MEMORY",
            "Value": "512"
          }
        ],
        "RuntimePlatform": null,
        "Secrets": null,
        "Ulimits": null,
        "User": null,
        "Vcpus": null,
        "Volumes": null
      },
      "EcsProperties": null,
      "EksProperties": null,
      "NodeProperties": null,
      "Parameters": {
        "input": "default"
      },
      "PlatformCapabilities": [
        "FARGATE"
      ],
      "PropagateTags": true,
      "RetryStrategy": {
        "Attempts": 3,
        "EvaluateOnExit": null
      },
      "SchedulingPriority": 0,
      "Status": "ACTIVE",
      "Tags": {
        "team": "data"
      },
      "Timeout": {
        "AttemptDurationSeconds": 120
      }
    }
  ],
  "deregisterMissing": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "arn:aws:batch:us-east-1:000000000000:job-definition/batch-jd-nowhere:1 does not exist."
  },
  "deregisterNameOnly": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "arn:aws:batch:us-east-1:000000000000:job-definition/batch-jd-nowhere does not exist."
  },
  "firstPage": [
    "first:11 ACTIVE",
    "first:10 INACTIVE"
  ],
  "inactive": [
    "first:10 INACTIVE",
    "first:1 INACTIVE"
  ],
  "otherFilter": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "Invalid nextToken"
  },
  "others": [
    {
      "JobDefinitionArn": "arn:aws:batch:us-east-1:000000000000:job-definition/other:3",
      "JobDefinitionName": "other",
      "Revision": 3,
      "Type": "container",
      "ConsumableResourceProperties": null,
      "ContainerOrchestrationType": "",
      "ContainerProperties": null,
      "EcsProperties": {
        "TaskProperties": [
          {
            "Containers": [
              {
                "Image": "busybox",
                "Command": null,
                "DependsOn": null,
                "Environment": null,
                "Essential": null,
                "FirelensConfiguration": null,
                "LinuxParameters": null,
                "LogConfiguration": null,
                "MountPoints": null,
                "Name": "main",
                "Privileged": null,
                "ReadonlyRootFilesystem": null,
                "RepositoryCredentials": null,
                "ResourceRequirements": null,
                "Secrets": null,
                "Ulimits": null,
                "User": null
              }
            ],
            "EnableExecuteCommand": null,
            "EphemeralStorage": null,
            "ExecutionRoleArn": null,
            "IpcMode": null,
            "NetworkConfiguration": null,
            "PidMode": null,
            "PlatformVersion": null,
            "RuntimePlatform": null,
            "TaskRoleArn": null,
            "Volumes": null
          }
        ]
      },
      "EksProperties": null,
      "NodeProperties": null,
      "Parameters": null,
      "PlatformCapabilities": null,
      "PropagateTags": null,
      "RetryStrategy": null,
      "SchedulingPriority": null,
      "Status": "ACTIVE",
      "Tags": null,
      "Timeout": null
    },
    {
      "JobDefinitionArn": "arn:aws:batch:us-east-1:000000000000:job-definition/other:2",
      "JobDefinitionName": "other",
      "Revision": 2,
      "Type": "container",
      "ConsumableResourceProperties": null,
      "ContainerOrchestrationType": "",
      "ContainerProperties": null,
      "EcsProperties": null,
      "EksProperties": {
        "PodProperties": {
          "Containers": [
            {
              "Image": "busybox",
              "Args": null,
              "Command": null,
              "Env": null,
              "ImagePullPolicy": null,
              "Name": null,
              "Resources": null,
              "SecurityContext": null,
              "VolumeMounts": null
            }
          ],
          "DnsPolicy": null,
          "HostNetwork": false,
          "ImagePullSecrets": null,
          "InitContainers": null,
          "Metadata": null,
          "ServiceAccountName": null,
          "ShareProcessNamespace": null,
          "Volumes": null
        }
      },
      "NodeProperties": null,
      "Parameters": null,
      "PlatformCapabilities": null,
      "PropagateTags": null,
      "RetryStrategy": null,
      "SchedulingPriority": null,
      "Status": "ACTIVE",
      "Tags": null,
      "Timeout": null
    },
    {
      "JobDefinitionArn": "arn:aws:batch:us-east-1:000000000000:job-definition/other:1",
      "JobDefinitionName": "other",
      "Revision": 1,
      "Type": "multinode",
      "ConsumableResourceProperties": null,
      "ContainerOrchestrationType": "",
      "ContainerProperties": null,
      "EcsProperties": null,
      "EksProperties": null,
      "NodeProperties": {
        "MainNode": 0,
        "NodeRangeProperties": [
          {
            "TargetNodes": "0:1",
            "ConsumableResourceProperties": null,
            "Container": null,
            "EcsProperties": null,
            "EksProperties": null,
            "InstanceTypes": null
          }
        ],
        "NumNodes": 2
      },
      "Parameters": null,
      "PlatformCapabilities": null,
      "PropagateTags": null,
      "RetryStrategy": null,
      "SchedulingPriority": null,
      "Status": "ACTIVE",
      "Tags": null,
      "Timeout": null
    }
  ],
  "registered": [
    [
      "first",
      "arn:aws:batch:us-east-1:000000000000:job-definition/first:1",
      1
    ],
    [
      "first",
      "arn:aws:batch:us-east-1:000000000000:job-definition/first:2",
      2
    ],
    [
      "first",
      "arn:aws:batch:us-east-1:000000000000:job-definition/first:3",
      3
    ],
    [
      "first",
      "arn:aws:batch:us-east-1:000000000000:job-definition/first:4",
      4
    ],
    [
      "first",
      "arn:aws:batch:us-east-1:000000000000:job-definition/first:5",
      5
    ],
    [
      "first",
      "arn:aws:batch:us-east-1:000000000000:job-definition/first:6",
      6
    ],
    [
      "first",
      "arn:aws:batch:us-east-1:000000000000:job-definition/first:7",
      7
    ],
    [
      "first",
      "arn:aws:batch:us-east-1:000000000000:job-definition/first:8",
      8
    ],
    [
      "first",
      "arn:aws:batch:us-east-1:000000000000:job-definition/first:9",
      9
    ],
    [
      "first",
      "arn:aws:batch:us-east-1:000000000000:job-definition/first:10",
      10
    ],
    [
      "first",
      "arn:aws:batch:us-east-1:000000000000:job-definition/first:11",
      11
    ],
    [
      "other",
      "arn:aws:batch:us-east-1:000000000000:job-definition/other:1",
      1
    ],
    [
      "other",
      "arn:aws:batch:us-east-1:000000000000:job-definition/other:2",
      2
    ],
    [
      "other",
      "arn:aws:batch:us-east-1:000000000000:job-definition/other:3",
      3
    ]
  ],
  "restPages": [
    "first:9 ACTIVE",
    "first:8 ACTIVE",
    "first:7 ACTIVE",
    "first:6 ACTIVE",
    "first:5 ACTIVE",
    "first:4 ACTIVE",
    "first:3 ACTIVE",
    "first:2 ACTIVE",
    "first:1 INACTIVE"
  ]
}