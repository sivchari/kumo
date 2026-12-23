{
  "AutoScalingGroupName": "asg-it-repeated",
  "AvailabilityZones": [
    "us-east-1a",
    "us-east-1b"
  ],
  "CreatedTime": "2026-12-23T07:45:00.915Z",
  "DefaultCooldown": 300,
  "DesiredCapacity": 1,
  "HealthCheckType": "EC2",
  "MaxSize": 5,
  "MinSize": 0,
  "AutoScalingGroupARN": "arn:aws:autoscaling:us-east-1:000000000000:autoScalingGroup:39550251-a150-4168-a330-4a33b5f42909:autoScalingGroupName/asg-it-repeated",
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
      "InstanceId": "i-cb289277df2afd450",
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
  "LaunchConfigurationName": "asg-it-repeated",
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