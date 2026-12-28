{
  "Arn": "arn:aws:ecs:us-east-1:123456789012:cluster/my-cluster",
  "RoleArn": "arn:aws:iam::123456789012:role/scheduler-role",
  "DeadLetterConfig": {
    "Arn": "arn:aws:sqs:us-east-1:123456789012:dead"
  },
  "EcsParameters": {
    "TaskDefinitionArn": "arn:aws:ecs:us-east-1:123456789012:task-definition/job:1",
    "CapacityProviderStrategy": [
      {
        "CapacityProvider": "FARGATE_SPOT",
        "Base": 1,
        "Weight": 3
      }
    ],
    "EnableECSManagedTags": true,
    "EnableExecuteCommand": false,
    "Group": "family:job",
    "LaunchType": "FARGATE",
    "NetworkConfiguration": {
      "AwsvpcConfiguration": {
        "Subnets": [
          "subnet-1",
          "subnet-2"
        ],
        "AssignPublicIp": "DISABLED",
        "SecurityGroups": [
          "sg-1"
        ]
      }
    },
    "PlacementConstraints": [
      {
        "Expression": "attribute:a == b",
        "Type": "memberOf"
      }
    ],
    "PlacementStrategy": [
      {
        "Field": "host",
        "Type": "spread"
      }
    ],
    "PlatformVersion": "1.4.0",
    "PropagateTags": "TASK_DEFINITION",
    "ReferenceId": "ref-1",
    "Tags": [
      {
        "Key": "env",
        "Value": "test"
      }
    ],
    "TaskCount": 2
  },
  "EventBridgeParameters": null,
  "Input": null,
  "KinesisParameters": null,
  "RetryPolicy": {
    "MaximumEventAgeInSeconds": 60,
    "MaximumRetryAttempts": 0
  },
  "SageMakerPipelineParameters": null,
  "SqsParameters": null
}