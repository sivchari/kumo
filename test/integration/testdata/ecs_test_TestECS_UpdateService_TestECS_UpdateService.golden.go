{
  "Service": {
    "AvailabilityZoneRebalancing": "",
    "CapacityProviderStrategy": null,
    "ClusterArn": "arn:aws:ecs:us-east-1:000000000000:cluster/test-cluster-update-service",
    "CreatedAt": "2027-01-02T15:46:10.055Z",
    "CreatedBy": "arn:aws:iam::000000000000:root",
    "CurrentServiceDeployment": null,
    "CurrentServiceRevisions": null,
    "DeploymentConfiguration": {
      "Alarms": null,
      "BakeTimeInMinutes": null,
      "CanaryConfiguration": null,
      "DeploymentCircuitBreaker": null,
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
        "CreatedAt": "2027-01-02T15:46:10.055Z",
        "DesiredCount": 3,
        "FailedTasks": 0,
        "FargateEphemeralStorage": null,
        "Id": "ecs-svc/5fb1686a",
        "LaunchType": "",
        "NetworkConfiguration": null,
        "PendingCount": 0,
        "PlatformFamily": null,
        "PlatformVersion": null,
        "RolloutState": "COMPLETED",
        "RolloutStateReason": "ECS deployment ecs-svc/5fb1686a completed.",
        "RunningCount": 1,
        "ServiceConnectConfiguration": null,
        "ServiceConnectResources": null,
        "Status": "PRIMARY",
        "TaskDefinition": "arn:aws:ecs:us-east-1:000000000000:task-definition/test-task-update-service:1",
        "UpdatedAt": "2027-01-02T15:46:10.055Z",
        "VolumeConfigurations": null,
        "VpcLatticeConfigurations": null
      }
    ],
    "DesiredCount": 3,
    "EnableECSManagedTags": false,
    "EnableExecuteCommand": false,
    "Events": [
      {
        "CreatedAt": "2027-01-02T15:46:10.055Z",
        "Id": "57d417e3",
        "Message": "(service test-service-update) has reached a steady state."
      },
      {
        "CreatedAt": "2027-01-02T15:46:10.055Z",
        "Id": "ea9e3655",
        "Message": "(service test-service-update) (deployment ecs-svc/5fb1686a) deployment completed."
      },
      {
        "CreatedAt": "2027-01-02T15:46:10.055Z",
        "Id": "505da4bb",
        "Message": "(service test-service-update) has started 1 tasks: (task 041f5cf9)."
      }
    ],
    "HealthCheckGracePeriodSeconds": null,
    "LaunchType": "EC2",
    "LoadBalancers": [],
    "NetworkConfiguration": null,
    "PendingCount": 2,
    "PlacementConstraints": null,
    "PlacementStrategy": null,
    "PlatformFamily": null,
    "PlatformVersion": null,
    "PropagateTags": "NONE",
    "ResourceManagementType": "",
    "RoleArn": null,
    "RunningCount": 1,
    "SchedulingStrategy": "REPLICA",
    "ServiceArn": "arn:aws:ecs:us-east-1:000000000000:service/test-cluster-update-service/test-service-update",
    "ServiceName": "test-service-update",
    "ServiceRegistries": null,
    "Status": "ACTIVE",
    "Tags": null,
    "TaskDefinition": "arn:aws:ecs:us-east-1:000000000000:task-definition/test-task-update-service:1",
    "TaskSets": null
  },
  "ResultMetadata": {}
}