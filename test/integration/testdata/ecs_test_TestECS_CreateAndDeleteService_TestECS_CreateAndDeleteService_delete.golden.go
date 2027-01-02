{
  "Service": {
    "AvailabilityZoneRebalancing": "",
    "CapacityProviderStrategy": null,
    "ClusterArn": "arn:aws:ecs:us-east-1:000000000000:cluster/test-cluster-service",
    "CreatedAt": "2027-01-02T15:46:10.05Z",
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
        "CreatedAt": "2027-01-02T15:46:10.05Z",
        "DesiredCount": 2,
        "FailedTasks": 0,
        "FargateEphemeralStorage": null,
        "Id": "ecs-svc/bd3be5f4",
        "LaunchType": "",
        "NetworkConfiguration": null,
        "PendingCount": 0,
        "PlatformFamily": null,
        "PlatformVersion": null,
        "RolloutState": "COMPLETED",
        "RolloutStateReason": "ECS deployment ecs-svc/bd3be5f4 completed.",
        "RunningCount": 2,
        "ServiceConnectConfiguration": null,
        "ServiceConnectResources": null,
        "Status": "PRIMARY",
        "TaskDefinition": "arn:aws:ecs:us-east-1:000000000000:task-definition/test-task-service:1",
        "UpdatedAt": "2027-01-02T15:46:10.05Z",
        "VolumeConfigurations": null,
        "VpcLatticeConfigurations": null
      }
    ],
    "DesiredCount": 2,
    "EnableECSManagedTags": false,
    "EnableExecuteCommand": false,
    "Events": [
      {
        "CreatedAt": "2027-01-02T15:46:10.05Z",
        "Id": "02d0fadb",
        "Message": "(service test-service) has reached a steady state."
      },
      {
        "CreatedAt": "2027-01-02T15:46:10.05Z",
        "Id": "7d376f61",
        "Message": "(service test-service) (deployment ecs-svc/bd3be5f4) deployment completed."
      },
      {
        "CreatedAt": "2027-01-02T15:46:10.05Z",
        "Id": "5b68867c",
        "Message": "(service test-service) has started 2 tasks: (task c05334ff) (task 480dd9c6)."
      }
    ],
    "HealthCheckGracePeriodSeconds": null,
    "LaunchType": "EC2",
    "LoadBalancers": [],
    "NetworkConfiguration": null,
    "PendingCount": 0,
    "PlacementConstraints": null,
    "PlacementStrategy": null,
    "PlatformFamily": null,
    "PlatformVersion": null,
    "PropagateTags": "NONE",
    "ResourceManagementType": "",
    "RoleArn": null,
    "RunningCount": 2,
    "SchedulingStrategy": "REPLICA",
    "ServiceArn": "arn:aws:ecs:us-east-1:000000000000:service/test-cluster-service/test-service",
    "ServiceName": "test-service",
    "ServiceRegistries": null,
    "Status": "DRAINING",
    "Tags": null,
    "TaskDefinition": "arn:aws:ecs:us-east-1:000000000000:task-definition/test-task-service:1",
    "TaskSets": null
  },
  "ResultMetadata": {}
}