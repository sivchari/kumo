{
  "AutoScalingGroupName": "asg-it-subnets",
  "AvailabilityZones": [
    "us-east-1a",
    "us-east-1b"
  ],
  "CreatedTime": "2026-12-23T06:09:54.579Z",
  "DefaultCooldown": 300,
  "DesiredCapacity": 2,
  "HealthCheckType": "EC2",
  "MaxSize": 4,
  "MinSize": 0,
  "AutoScalingGroupARN": "arn:aws:autoscaling:us-east-1:000000000000:autoScalingGroup:40e4c358-6fc8-4d6e-a56f-129635504ffc:autoScalingGroupName/asg-it-subnets",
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
      "InstanceId": "i-d100c80fbce290a5f",
      "LifecycleState": "InService",
      "ProtectedFromScaleIn": false,
      "AvailabilityZoneId": null,
      "ImageId": null,
      "InstanceType": "t3.micro",
      "LaunchConfigurationName": "asg-it-subnets",
      "LaunchTemplate": null,
      "WeightedCapacity": null
    },
    {
      "AvailabilityZone": "us-east-1b",
      "HealthStatus": "Healthy",
      "InstanceId": "i-5fb4b8c743efe1335",
      "LifecycleState": "InService",
      "ProtectedFromScaleIn": false,
      "AvailabilityZoneId": null,
      "ImageId": null,
      "InstanceType": "t3.micro",
      "LaunchConfigurationName": "asg-it-subnets",
      "LaunchTemplate": null,
      "WeightedCapacity": null
    }
  ],
  "LaunchConfigurationName": "asg-it-subnets",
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
  "VPCZoneIdentifier": "subnet-55b16084-aabc-4e1,subnet-75222391-0113-47d",
  "WarmPoolConfiguration": null,
  "WarmPoolSize": null
}