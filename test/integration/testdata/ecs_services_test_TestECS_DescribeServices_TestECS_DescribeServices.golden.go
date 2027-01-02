{
  "1 created": {
    "failures": [
      "none MISSING"
    ],
    "services": [
      {
        "AvailabilityZoneRebalancing": "",
        "CapacityProviderStrategy": null,
        "ClusterArn": "arn:aws:ecs:us-east-1:000000000000:cluster/described",
        "CreatedAt": "2027-01-02T15:42:15.827Z",
        "CreatedBy": "arn:aws:iam::000000000000:root",
        "CurrentServiceDeployment": null,
        "CurrentServiceRevisions": null,
        "DeploymentConfiguration": {
          "Alarms": null,
          "BakeTimeInMinutes": null,
          "CanaryConfiguration": null,
          "DeploymentCircuitBreaker": {
            "Enable": true,
            "Rollback": true
          },
          "LifecycleHooks": null,
          "LinearConfiguration": null,
          "MaximumPercent": 200,
          "MinimumHealthyPercent": 100,
          "Strategy": ""
        },
        "DeploymentController": {
          "Type": "ECS"
        },
        "Deployments": [
          {
            "CapacityProviderStrategy": null,
            "CreatedAt": "2027-01-02T15:42:15.827Z",
            "DesiredCount": 0,
            "FailedTasks": 0,
            "FargateEphemeralStorage": null,
            "Id": "ecs-svc/c3364e6e",
            "LaunchType": "",
            "NetworkConfiguration": null,
            "PendingCount": 0,
            "PlatformFamily": null,
            "PlatformVersion": null,
            "RolloutState": "COMPLETED",
            "RolloutStateReason": "ECS deployment ecs-svc/c3364e6e completed.",
            "RunningCount": 0,
            "ServiceConnectConfiguration": null,
            "ServiceConnectResources": null,
            "Status": "PRIMARY",
            "TaskDefinition": "arn:aws:ecs:us-east-1:000000000000:task-definition/described-1798904535826362000:1",
            "UpdatedAt": "2027-01-02T15:42:15.827Z",
            "VolumeConfigurations": null,
            "VpcLatticeConfigurations": null
          }
        ],
        "DesiredCount": 0,
        "EnableECSManagedTags": true,
        "EnableExecuteCommand": false,
        "Events": [
          {
            "CreatedAt": "2027-01-02T15:42:15.827Z",
            "Id": "3ad22d89",
            "Message": "(service web) has reached a steady state."
          },
          {
            "CreatedAt": "2027-01-02T15:42:15.827Z",
            "Id": "838f0c0e",
            "Message": "(service web) (deployment ecs-svc/c3364e6e) deployment completed."
          }
        ],
        "HealthCheckGracePeriodSeconds": 30,
        "LaunchType": "FARGATE",
        "LoadBalancers": [
          {
            "AdvancedConfiguration": null,
            "ContainerName": "web",
            "ContainerPort": 80,
            "LoadBalancerName": "classic",
            "TargetGroupArn": null
          }
        ],
        "NetworkConfiguration": {
          "AwsvpcConfiguration": {
            "Subnets": [
              "subnet-one"
            ],
            "AssignPublicIp": "",
            "SecurityGroups": [
              "sg-one"
            ]
          }
        },
        "PendingCount": 0,
        "PlacementConstraints": null,
        "PlacementStrategy": [
          {
            "Field": "attribute:ecs.availability-zone",
            "Type": "spread"
          }
        ],
        "PlatformFamily": null,
        "PlatformVersion": "LATEST",
        "PropagateTags": "NONE",
        "ResourceManagementType": "",
        "RoleArn": null,
        "RunningCount": 0,
        "SchedulingStrategy": "REPLICA",
        "ServiceArn": "arn:aws:ecs:us-east-1:000000000000:service/described/web",
        "ServiceName": "web",
        "ServiceRegistries": null,
        "Status": "ACTIVE",
        "Tags": [
          {
            "Key": "env",
            "Value": "test"
          }
        ],
        "TaskDefinition": "arn:aws:ecs:us-east-1:000000000000:task-definition/described-1798904535826362000:1",
        "TaskSets": null
      }
    ]
  },
  "2 updated": {
    "failures": null,
    "services": [
      {
        "AvailabilityZoneRebalancing": "",
        "CapacityProviderStrategy": null,
        "ClusterArn": "arn:aws:ecs:us-east-1:000000000000:cluster/described",
        "CreatedAt": "2027-01-02T15:42:15.827Z",
        "CreatedBy": "arn:aws:iam::000000000000:root",
        "CurrentServiceDeployment": null,
        "CurrentServiceRevisions": null,
        "DeploymentConfiguration": {
          "Alarms": null,
          "BakeTimeInMinutes": null,
          "CanaryConfiguration": null,
          "DeploymentCircuitBreaker": {
            "Enable": true,
            "Rollback": true
          },
          "LifecycleHooks": null,
          "LinearConfiguration": null,
          "MaximumPercent": 200,
          "MinimumHealthyPercent": 100,
          "Strategy": ""
        },
        "DeploymentController": {
          "Type": "ECS"
        },
        "Deployments": [
          {
            "CapacityProviderStrategy": null,
            "CreatedAt": "2027-01-02T15:42:15.827Z",
            "DesiredCount": 0,
            "FailedTasks": 0,
            "FargateEphemeralStorage": null,
            "Id": "ecs-svc/4bee808d",
            "LaunchType": "",
            "NetworkConfiguration": null,
            "PendingCount": 0,
            "PlatformFamily": null,
            "PlatformVersion": null,
            "RolloutState": "COMPLETED",
            "RolloutStateReason": "ECS deployment ecs-svc/4bee808d completed.",
            "RunningCount": 0,
            "ServiceConnectConfiguration": null,
            "ServiceConnectResources": null,
            "Status": "PRIMARY",
            "TaskDefinition": "arn:aws:ecs:us-east-1:000000000000:task-definition/described-1798904535826362000:1",
            "UpdatedAt": "2027-01-02T15:42:15.827Z",
            "VolumeConfigurations": null,
            "VpcLatticeConfigurations": null
          }
        ],
        "DesiredCount": 0,
        "EnableECSManagedTags": false,
        "EnableExecuteCommand": true,
        "Events": [
          {
            "CreatedAt": "2027-01-02T15:42:15.827Z",
            "Id": "14f45a64",
            "Message": "(service web) has reached a steady state."
          },
          {
            "CreatedAt": "2027-01-02T15:42:15.827Z",
            "Id": "2bbd57f3",
            "Message": "(service web) (deployment ecs-svc/4bee808d) deployment completed."
          },
          {
            "CreatedAt": "2027-01-02T15:42:15.827Z",
            "Id": "3ad22d89",
            "Message": "(service web) has reached a steady state."
          },
          {
            "CreatedAt": "2027-01-02T15:42:15.827Z",
            "Id": "838f0c0e",
            "Message": "(service web) (deployment ecs-svc/c3364e6e) deployment completed."
          }
        ],
        "HealthCheckGracePeriodSeconds": 60,
        "LaunchType": "FARGATE",
        "LoadBalancers": [],
        "NetworkConfiguration": {
          "AwsvpcConfiguration": {
            "Subnets": [
              "subnet-one"
            ],
            "AssignPublicIp": "",
            "SecurityGroups": [
              "sg-one"
            ]
          }
        },
        "PendingCount": 0,
        "PlacementConstraints": null,
        "PlacementStrategy": [
          {
            "Field": "attribute:ecs.availability-zone",
            "Type": "spread"
          }
        ],
        "PlatformFamily": null,
        "PlatformVersion": "LATEST",
        "PropagateTags": "NONE",
        "ResourceManagementType": "",
        "RoleArn": null,
        "RunningCount": 0,
        "SchedulingStrategy": "REPLICA",
        "ServiceArn": "arn:aws:ecs:us-east-1:000000000000:service/described/web",
        "ServiceName": "web",
        "ServiceRegistries": null,
        "Status": "ACTIVE",
        "Tags": null,
        "TaskDefinition": "arn:aws:ecs:us-east-1:000000000000:task-definition/described-1798904535826362000:1",
        "TaskSets": null
      }
    ]
  },
  "3 create again": "ServiceAlreadyExistsException",
  "4 deleted": {
    "failures": null,
    "services": [
      {
        "AvailabilityZoneRebalancing": "",
        "CapacityProviderStrategy": null,
        "ClusterArn": "arn:aws:ecs:us-east-1:000000000000:cluster/described",
        "CreatedAt": "2027-01-02T15:42:15.827Z",
        "CreatedBy": "arn:aws:iam::000000000000:root",
        "CurrentServiceDeployment": null,
        "CurrentServiceRevisions": null,
        "DeploymentConfiguration": {
          "Alarms": null,
          "BakeTimeInMinutes": null,
          "CanaryConfiguration": null,
          "DeploymentCircuitBreaker": {
            "Enable": true,
            "Rollback": true
          },
          "LifecycleHooks": null,
          "LinearConfiguration": null,
          "MaximumPercent": 200,
          "MinimumHealthyPercent": 100,
          "Strategy": ""
        },
        "DeploymentController": {
          "Type": "ECS"
        },
        "Deployments": [
          {
            "CapacityProviderStrategy": null,
            "CreatedAt": "2027-01-02T15:42:15.827Z",
            "DesiredCount": 0,
            "FailedTasks": 0,
            "FargateEphemeralStorage": null,
            "Id": "ecs-svc/4bee808d",
            "LaunchType": "",
            "NetworkConfiguration": null,
            "PendingCount": 0,
            "PlatformFamily": null,
            "PlatformVersion": null,
            "RolloutState": "COMPLETED",
            "RolloutStateReason": "ECS deployment ecs-svc/4bee808d completed.",
            "RunningCount": 0,
            "ServiceConnectConfiguration": null,
            "ServiceConnectResources": null,
            "Status": "PRIMARY",
            "TaskDefinition": "arn:aws:ecs:us-east-1:000000000000:task-definition/described-1798904535826362000:1",
            "UpdatedAt": "2027-01-02T15:42:15.827Z",
            "VolumeConfigurations": null,
            "VpcLatticeConfigurations": null
          }
        ],
        "DesiredCount": 0,
        "EnableECSManagedTags": false,
        "EnableExecuteCommand": true,
        "Events": [
          {
            "CreatedAt": "2027-01-02T15:42:15.827Z",
            "Id": "14f45a64",
            "Message": "(service web) has reached a steady state."
          },
          {
            "CreatedAt": "2027-01-02T15:42:15.827Z",
            "Id": "2bbd57f3",
            "Message": "(service web) (deployment ecs-svc/4bee808d) deployment completed."
          },
          {
            "CreatedAt": "2027-01-02T15:42:15.827Z",
            "Id": "3ad22d89",
            "Message": "(service web) has reached a steady state."
          },
          {
            "CreatedAt": "2027-01-02T15:42:15.827Z",
            "Id": "838f0c0e",
            "Message": "(service web) (deployment ecs-svc/c3364e6e) deployment completed."
          }
        ],
        "HealthCheckGracePeriodSeconds": 60,
        "LaunchType": "FARGATE",
        "LoadBalancers": [],
        "NetworkConfiguration": {
          "AwsvpcConfiguration": {
            "Subnets": [
              "subnet-one"
            ],
            "AssignPublicIp": "",
            "SecurityGroups": [
              "sg-one"
            ]
          }
        },
        "PendingCount": 0,
        "PlacementConstraints": null,
        "PlacementStrategy": [
          {
            "Field": "attribute:ecs.availability-zone",
            "Type": "spread"
          }
        ],
        "PlatformFamily": null,
        "PlatformVersion": "LATEST",
        "PropagateTags": "NONE",
        "ResourceManagementType": "",
        "RoleArn": null,
        "RunningCount": 0,
        "SchedulingStrategy": "REPLICA",
        "ServiceArn": "arn:aws:ecs:us-east-1:000000000000:service/described/web",
        "ServiceName": "web",
        "ServiceRegistries": null,
        "Status": "INACTIVE",
        "Tags": null,
        "TaskDefinition": "arn:aws:ecs:us-east-1:000000000000:task-definition/described-1798904535826362000:1",
        "TaskSets": null
      }
    ]
  },
  "5 listed": 0,
  "6 update the deleted": "ServiceNotActiveException",
  "7 delete again": "ServiceNotFoundException",
  "8 unknown cluster": "ClusterNotFoundException"
}