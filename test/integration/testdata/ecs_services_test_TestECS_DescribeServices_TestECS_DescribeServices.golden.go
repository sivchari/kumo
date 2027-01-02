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
        "CreatedAt": null,
        "CreatedBy": null,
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
        "DeploymentController": null,
        "Deployments": [
          {
            "CapacityProviderStrategy": null,
            "CreatedAt": "2027-01-02T14:35:43.808Z",
            "DesiredCount": 0,
            "FailedTasks": 0,
            "FargateEphemeralStorage": null,
            "Id": "bc83db9a",
            "LaunchType": "",
            "NetworkConfiguration": null,
            "PendingCount": 0,
            "PlatformFamily": null,
            "PlatformVersion": null,
            "RolloutState": "",
            "RolloutStateReason": null,
            "RunningCount": 0,
            "ServiceConnectConfiguration": null,
            "ServiceConnectResources": null,
            "Status": "PRIMARY",
            "TaskDefinition": "arn:aws:ecs:us-east-1:000000000000:task-definition/described:1",
            "UpdatedAt": "2027-01-02T14:35:43.808Z",
            "VolumeConfigurations": null,
            "VpcLatticeConfigurations": null
          }
        ],
        "DesiredCount": 0,
        "EnableECSManagedTags": false,
        "EnableExecuteCommand": false,
        "Events": null,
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
        "TaskDefinition": "arn:aws:ecs:us-east-1:000000000000:task-definition/described:1",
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
        "CreatedAt": null,
        "CreatedBy": null,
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
        "DeploymentController": null,
        "Deployments": [
          {
            "CapacityProviderStrategy": null,
            "CreatedAt": "2027-01-02T14:35:43.808Z",
            "DesiredCount": 0,
            "FailedTasks": 0,
            "FargateEphemeralStorage": null,
            "Id": "bc83db9a",
            "LaunchType": "",
            "NetworkConfiguration": null,
            "PendingCount": 0,
            "PlatformFamily": null,
            "PlatformVersion": null,
            "RolloutState": "",
            "RolloutStateReason": null,
            "RunningCount": 0,
            "ServiceConnectConfiguration": null,
            "ServiceConnectResources": null,
            "Status": "PRIMARY",
            "TaskDefinition": "arn:aws:ecs:us-east-1:000000000000:task-definition/described:1",
            "UpdatedAt": "2027-01-02T14:35:43.81Z",
            "VolumeConfigurations": null,
            "VpcLatticeConfigurations": null
          }
        ],
        "DesiredCount": 0,
        "EnableECSManagedTags": false,
        "EnableExecuteCommand": true,
        "Events": null,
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
        "TaskDefinition": "arn:aws:ecs:us-east-1:000000000000:task-definition/described:1",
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
        "CreatedAt": null,
        "CreatedBy": null,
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
        "DeploymentController": null,
        "Deployments": [
          {
            "CapacityProviderStrategy": null,
            "CreatedAt": "2027-01-02T14:35:43.808Z",
            "DesiredCount": 0,
            "FailedTasks": 0,
            "FargateEphemeralStorage": null,
            "Id": "bc83db9a",
            "LaunchType": "",
            "NetworkConfiguration": null,
            "PendingCount": 0,
            "PlatformFamily": null,
            "PlatformVersion": null,
            "RolloutState": "",
            "RolloutStateReason": null,
            "RunningCount": 0,
            "ServiceConnectConfiguration": null,
            "ServiceConnectResources": null,
            "Status": "PRIMARY",
            "TaskDefinition": "arn:aws:ecs:us-east-1:000000000000:task-definition/described:1",
            "UpdatedAt": "2027-01-02T14:35:43.81Z",
            "VolumeConfigurations": null,
            "VpcLatticeConfigurations": null
          }
        ],
        "DesiredCount": 0,
        "EnableECSManagedTags": false,
        "EnableExecuteCommand": true,
        "Events": null,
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
        "TaskDefinition": "arn:aws:ecs:us-east-1:000000000000:task-definition/described:1",
        "TaskSets": null
      }
    ]
  },
  "5 listed": 0,
  "6 update the deleted": "ServiceNotActiveException",
  "7 delete again": "ServiceNotFoundException",
  "8 unknown cluster": "ClusterNotFoundException"
}