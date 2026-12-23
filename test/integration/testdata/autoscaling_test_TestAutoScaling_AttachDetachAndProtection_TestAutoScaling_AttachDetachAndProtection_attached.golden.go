{
  "AutoScalingGroupName": "asg-it-attach",
  "AvailabilityZones": [
    "us-east-1a",
    "us-east-1b"
  ],
  "CreatedTime": "2026-12-23T06:09:54.587Z",
  "DefaultCooldown": 300,
  "DesiredCapacity": 2,
  "HealthCheckType": "EC2",
  "MaxSize": 3,
  "MinSize": 0,
  "AutoScalingGroupARN": "arn:aws:autoscaling:us-east-1:000000000000:autoScalingGroup:13a72554-d3d5-4931-80e7-4022bac38924:autoScalingGroupName/asg-it-attach",
  "AvailabilityZoneDistribution": {
    "CapacityDistributionStrategy": "balanced-best-effort"
  },
  "AvailabilityZoneIds": null,
  "AvailabilityZoneImpairmentPolicy": null,
  "CapacityRebalance": false,
  "CapacityReservationSpecification": null,
  "Context": null,
  "DefaultInstanceWarmup": null,
  "DeletionProtection": "none",
  "DesiredCapacityType": null,
  "EnabledMetrics": [],
  "HealthCheckGracePeriod": 0,
  "InstanceLifecyclePolicy": null,
  "InstanceMaintenancePolicy": null,
  "Instances": [
    {
      "AvailabilityZone": "us-east-1a",
      "HealthStatus": "Healthy",
      "InstanceId": "i-e52ba9ab225792ab1",
      "LifecycleState": "InService",
      "ProtectedFromScaleIn": false,
      "AvailabilityZoneId": null,
      "ImageId": null,
      "InstanceType": "t3.micro",
      "LaunchConfigurationName": "asg-it-attach",
      "LaunchTemplate": null,
      "WeightedCapacity": null
    },
    {
      "AvailabilityZone": "us-east-1b",
      "HealthStatus": "Healthy",
      "InstanceId": "i-47a8cfabe6d5b6c4f",
      "LifecycleState": "InService",
      "ProtectedFromScaleIn": false,
      "AvailabilityZoneId": null,
      "ImageId": null,
      "InstanceType": null,
      "LaunchConfigurationName": null,
      "LaunchTemplate": null,
      "WeightedCapacity": null
    }
  ],
  "LaunchConfigurationName": "asg-it-attach",
  "LaunchTemplate": null,
  "LoadBalancerNames": null,
  "MaxInstanceLifetime": null,
  "MixedInstancesPolicy": null,
  "NewInstancesProtectedFromScaleIn": false,
  "Operator": null,
  "PlacementGroup": null,
  "PredictedCapacity": null,
  "ServiceLinkedRoleARN": "arn:aws:iam::000000000000:role/aws-service-role/autoscaling.amazonaws.com/AWSServiceRoleForAutoScaling",
  "Status": null,
  "SuspendedProcesses": [],
  "Tags": [],
  "TargetGroupARNs": [],
  "TerminationPolicies": [
    "Default"
  ],
  "TrafficSources": [],
  "VPCZoneIdentifier": "",
  "WarmPoolConfiguration": null,
  "WarmPoolSize": null
}