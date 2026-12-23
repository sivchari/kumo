{
  "AutoScalingGroupName": "asg-it-replace",
  "AvailabilityZones": [
    "us-east-1a",
    "us-east-1b"
  ],
  "CreatedTime": "2026-12-23T06:09:54.559Z",
  "DefaultCooldown": 300,
  "DesiredCapacity": 1,
  "HealthCheckType": "EC2",
  "MaxSize": 3,
  "MinSize": 1,
  "AutoScalingGroupARN": "arn:aws:autoscaling:us-east-1:000000000000:autoScalingGroup:c46d40a3-eafb-4209-9b13-4cfbc568c9fc:autoScalingGroupName/asg-it-replace",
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
      "AvailabilityZone": "us-east-1b",
      "HealthStatus": "Healthy",
      "InstanceId": "i-a95efc3a1d0ce0dae",
      "LifecycleState": "InService",
      "ProtectedFromScaleIn": false,
      "AvailabilityZoneId": null,
      "ImageId": null,
      "InstanceType": "t3.micro",
      "LaunchConfigurationName": "asg-it-replace",
      "LaunchTemplate": null,
      "WeightedCapacity": null
    }
  ],
  "LaunchConfigurationName": "asg-it-replace",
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