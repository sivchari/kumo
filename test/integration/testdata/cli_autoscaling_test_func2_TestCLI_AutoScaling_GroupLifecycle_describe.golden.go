{
  "AutoScalingGroups": [
    {
      "AutoScalingGroupARN": "arn:aws:autoscaling:us-east-1:000000000000:autoScalingGroup:5a69dda5-7690-4853-96d8-ce4c00c9c4ca:autoScalingGroupName/asg-cli-group",
      "AutoScalingGroupName": "asg-cli-group",
      "AvailabilityZoneDistribution": {
        "CapacityDistributionStrategy": "balanced-best-effort"
      },
      "AvailabilityZoneIds": null,
      "AvailabilityZoneImpairmentPolicy": null,
      "AvailabilityZones": [
        "us-east-1a"
      ],
      "CapacityRebalance": false,
      "CapacityReservationSpecification": null,
      "Context": null,
      "CreatedTime": "2026-12-23T06:09:54.647Z",
      "DefaultCooldown": 300,
      "DefaultInstanceWarmup": null,
      "DeletionProtection": "none",
      "DesiredCapacity": 2,
      "DesiredCapacityType": null,
      "EnabledMetrics": [],
      "HealthCheckGracePeriod": 0,
      "HealthCheckType": "EC2",
      "InstanceLifecyclePolicy": null,
      "InstanceMaintenancePolicy": null,
      "Instances": [
        {
          "AvailabilityZone": "us-east-1a",
          "AvailabilityZoneId": null,
          "HealthStatus": "Healthy",
          "ImageId": null,
          "InstanceId": "i-eb8d509088154c0e6",
          "InstanceType": "t3.micro",
          "LaunchConfigurationName": "asg-cli-group",
          "LaunchTemplate": null,
          "LifecycleState": "InService",
          "ProtectedFromScaleIn": false,
          "WeightedCapacity": null
        },
        {
          "AvailabilityZone": "us-east-1a",
          "AvailabilityZoneId": null,
          "HealthStatus": "Healthy",
          "ImageId": null,
          "InstanceId": "i-9fd29a570e58cb510",
          "InstanceType": "t3.micro",
          "LaunchConfigurationName": "asg-cli-group",
          "LaunchTemplate": null,
          "LifecycleState": "InService",
          "ProtectedFromScaleIn": false,
          "WeightedCapacity": null
        }
      ],
      "LaunchConfigurationName": "asg-cli-group",
      "LaunchTemplate": null,
      "LoadBalancerNames": null,
      "MaxInstanceLifetime": null,
      "MaxSize": 3,
      "MinSize": 1,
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
  ],
  "NextToken": null,
  "ResultMetadata": {}
}