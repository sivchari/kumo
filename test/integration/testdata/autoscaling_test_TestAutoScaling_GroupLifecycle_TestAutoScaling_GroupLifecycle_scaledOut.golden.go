{
  "AutoScalingGroupName": "asg-it-group",
  "AvailabilityZones": [
    "us-east-1a",
    "us-east-1b"
  ],
  "CreatedTime": "2026-12-23T06:09:54.549Z",
  "DefaultCooldown": 300,
  "DesiredCapacity": 4,
  "HealthCheckType": "EC2",
  "MaxSize": 4,
  "MinSize": 1,
  "AutoScalingGroupARN": "arn:aws:autoscaling:us-east-1:000000000000:autoScalingGroup:684f3087-1662-4408-8f2a-2fd7ca06d9d9:autoScalingGroupName/asg-it-group",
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
  "HealthCheckGracePeriod": 300,
  "InstanceLifecyclePolicy": null,
  "InstanceMaintenancePolicy": null,
  "Instances": [
    {
      "AvailabilityZone": "us-east-1a",
      "HealthStatus": "Healthy",
      "InstanceId": "i-fc65583c0c171c6d9",
      "LifecycleState": "InService",
      "ProtectedFromScaleIn": false,
      "AvailabilityZoneId": null,
      "ImageId": null,
      "InstanceType": "t3.micro",
      "LaunchConfigurationName": "asg-it-group",
      "LaunchTemplate": null,
      "WeightedCapacity": null
    },
    {
      "AvailabilityZone": "us-east-1b",
      "HealthStatus": "Healthy",
      "InstanceId": "i-e21f787a83f762b44",
      "LifecycleState": "InService",
      "ProtectedFromScaleIn": false,
      "AvailabilityZoneId": null,
      "ImageId": null,
      "InstanceType": "t3.micro",
      "LaunchConfigurationName": "asg-it-group",
      "LaunchTemplate": null,
      "WeightedCapacity": null
    },
    {
      "AvailabilityZone": "us-east-1a",
      "HealthStatus": "Healthy",
      "InstanceId": "i-13f07be6b22fb281b",
      "LifecycleState": "InService",
      "ProtectedFromScaleIn": false,
      "AvailabilityZoneId": null,
      "ImageId": null,
      "InstanceType": "t3.micro",
      "LaunchConfigurationName": "asg-it-group",
      "LaunchTemplate": null,
      "WeightedCapacity": null
    },
    {
      "AvailabilityZone": "us-east-1b",
      "HealthStatus": "Healthy",
      "InstanceId": "i-e74e6a1bcb7d9060c",
      "LifecycleState": "InService",
      "ProtectedFromScaleIn": false,
      "AvailabilityZoneId": null,
      "ImageId": null,
      "InstanceType": "t3.micro",
      "LaunchConfigurationName": "asg-it-group",
      "LaunchTemplate": null,
      "WeightedCapacity": null
    }
  ],
  "LaunchConfigurationName": "asg-it-group",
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
  "Tags": [
    {
      "Key": "Name",
      "PropagateAtLaunch": true,
      "ResourceId": "asg-it-group",
      "ResourceType": "auto-scaling-group",
      "Value": "web"
    },
    {
      "Key": "Owner",
      "PropagateAtLaunch": false,
      "ResourceId": "asg-it-group",
      "ResourceType": "auto-scaling-group",
      "Value": "team"
    }
  ],
  "TargetGroupARNs": [],
  "TerminationPolicies": [
    "Default"
  ],
  "TrafficSources": [],
  "VPCZoneIdentifier": "",
  "WarmPoolConfiguration": null,
  "WarmPoolSize": null
}