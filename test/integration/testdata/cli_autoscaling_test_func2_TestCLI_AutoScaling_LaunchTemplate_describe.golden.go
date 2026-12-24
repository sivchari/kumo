{
  "AutoScalingGroups": [
    {
      "AutoScalingGroupARN": "arn:aws:autoscaling:us-east-1:000000000000:autoScalingGroup:21b90797-eb15-4d10-9c12-54aa0c4cc31f:autoScalingGroupName/asg-cli-lt",
      "AutoScalingGroupName": "asg-cli-lt",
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
      "CreatedTime": "2026-12-24T05:02:08.144Z",
      "DefaultCooldown": 300,
      "DefaultInstanceWarmup": null,
      "DeletionProtection": "none",
      "DesiredCapacity": 1,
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
          "InstanceId": "i-d6c08d77f5de0780f",
          "InstanceType": "t3.micro",
          "LaunchConfigurationName": null,
          "LaunchTemplate": {
            "LaunchTemplateId": "lt-c5d3f052a4f7a09c8",
            "LaunchTemplateName": "asg-cli-lt",
            "Version": "1"
          },
          "LifecycleState": "InService",
          "ProtectedFromScaleIn": false,
          "WeightedCapacity": null
        }
      ],
      "LaunchConfigurationName": null,
      "LaunchTemplate": {
        "LaunchTemplateId": "lt-c5d3f052a4f7a09c8",
        "LaunchTemplateName": "asg-cli-lt",
        "Version": "$Latest"
      },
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