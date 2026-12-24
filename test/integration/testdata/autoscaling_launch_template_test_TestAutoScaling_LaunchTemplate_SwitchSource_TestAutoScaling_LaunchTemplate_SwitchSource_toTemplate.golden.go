{
  "AutoScalingGroupName": "asg-it-lt-switch",
  "AvailabilityZones": [
    "us-east-1a"
  ],
  "CreatedTime": "2026-12-24T05:00:50.448Z",
  "DefaultCooldown": 300,
  "DesiredCapacity": 2,
  "HealthCheckType": "EC2",
  "MaxSize": 8,
  "MinSize": 0,
  "AutoScalingGroupARN": "arn:aws:autoscaling:us-east-1:000000000000:autoScalingGroup:fbeb5a68-26df-4a91-b280-4f9ce6a882d7:autoScalingGroupName/asg-it-lt-switch",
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
      "InstanceId": "i-106b8b9bfe3ef98f8",
      "LifecycleState": "InService",
      "ProtectedFromScaleIn": false,
      "AvailabilityZoneId": null,
      "ImageId": null,
      "InstanceType": "t3.micro",
      "LaunchConfigurationName": "asg-it-lt-switch",
      "LaunchTemplate": null,
      "WeightedCapacity": null
    },
    {
      "AvailabilityZone": "us-east-1a",
      "HealthStatus": "Healthy",
      "InstanceId": "i-fbff464ff4582d539",
      "LifecycleState": "InService",
      "ProtectedFromScaleIn": false,
      "AvailabilityZoneId": null,
      "ImageId": null,
      "InstanceType": "t3.small",
      "LaunchConfigurationName": null,
      "LaunchTemplate": {
        "LaunchTemplateId": "lt-0c945bb5b9d61f55c",
        "LaunchTemplateName": "asg-it-lt-switch",
        "Version": "1"
      },
      "WeightedCapacity": null
    }
  ],
  "LaunchConfigurationName": null,
  "LaunchTemplate": {
    "LaunchTemplateId": "lt-0c945bb5b9d61f55c",
    "LaunchTemplateName": "asg-it-lt-switch",
    "Version": "1"
  },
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