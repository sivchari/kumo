{
  "AutoScalingGroupName": "asg-it-mixed",
  "AvailabilityZones": [
    "us-east-1a"
  ],
  "CreatedTime": "2026-12-28T23:04:11.576Z",
  "DefaultCooldown": 300,
  "DesiredCapacity": 1,
  "HealthCheckType": "EC2",
  "MaxSize": 8,
  "MinSize": 0,
  "AutoScalingGroupARN": "arn:aws:autoscaling:us-east-1:000000000000:autoScalingGroup:8e909c46-b6c6-4252-bd33-84dcb8ed2510:autoScalingGroupName/asg-it-mixed",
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
      "InstanceId": "i-c1464e5fe8f2a3e9a",
      "LifecycleState": "InService",
      "ProtectedFromScaleIn": false,
      "AvailabilityZoneId": null,
      "ImageId": null,
      "InstanceType": "t3.small",
      "LaunchConfigurationName": null,
      "LaunchTemplate": {
        "LaunchTemplateId": "lt-0faed0a484ded4222",
        "LaunchTemplateName": "asg-it-mixed",
        "Version": "1"
      },
      "WeightedCapacity": null
    }
  ],
  "LaunchConfigurationName": null,
  "LaunchTemplate": null,
  "LoadBalancerNames": null,
  "MaxInstanceLifetime": null,
  "MixedInstancesPolicy": {
    "InstancesDistribution": {
      "DistributionSegments": null,
      "OnDemandAllocationStrategy": "prioritized",
      "OnDemandBaseCapacity": 1,
      "OnDemandPercentageAboveBaseCapacity": 0,
      "SpotAllocationStrategy": "capacity-optimized",
      "SpotInstancePools": null,
      "SpotMaxPrice": null
    },
    "LaunchTemplate": {
      "LaunchTemplateSpecification": {
        "LaunchTemplateId": "lt-0faed0a484ded4222",
        "LaunchTemplateName": "asg-it-mixed",
        "Version": "$Latest"
      },
      "Overrides": [
        {
          "ImageId": null,
          "InstanceRequirements": null,
          "InstanceType": "t3.large",
          "LaunchTemplateSpecification": null,
          "WeightedCapacity": null
        }
      ]
    }
  },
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