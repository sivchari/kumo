{
  "AutoScalingGroupName": "asg-it-mixed",
  "AvailabilityZones": [
    "us-east-1a"
  ],
  "CreatedTime": "2026-12-24T05:00:50.473Z",
  "DefaultCooldown": 300,
  "DesiredCapacity": 4,
  "HealthCheckType": "EC2",
  "MaxSize": 8,
  "MinSize": 0,
  "AutoScalingGroupARN": "arn:aws:autoscaling:us-east-1:000000000000:autoScalingGroup:41c8ab33-fa75-4cbf-9e2e-a1709395eee5:autoScalingGroupName/asg-it-mixed",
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
      "InstanceId": "i-ba9c19107f3d404fa",
      "LifecycleState": "InService",
      "ProtectedFromScaleIn": false,
      "AvailabilityZoneId": null,
      "ImageId": null,
      "InstanceType": "t3.small",
      "LaunchConfigurationName": null,
      "LaunchTemplate": {
        "LaunchTemplateId": "lt-23f34dc1b39248b03",
        "LaunchTemplateName": "asg-it-mixed",
        "Version": "1"
      },
      "WeightedCapacity": null
    },
    {
      "AvailabilityZone": "us-east-1a",
      "HealthStatus": "Healthy",
      "InstanceId": "i-503999950e003ad9f",
      "LifecycleState": "InService",
      "ProtectedFromScaleIn": false,
      "AvailabilityZoneId": null,
      "ImageId": null,
      "InstanceType": "t3.small",
      "LaunchConfigurationName": null,
      "LaunchTemplate": {
        "LaunchTemplateId": "lt-23f34dc1b39248b03",
        "LaunchTemplateName": "asg-it-mixed",
        "Version": "1"
      },
      "WeightedCapacity": null
    },
    {
      "AvailabilityZone": "us-east-1a",
      "HealthStatus": "Healthy",
      "InstanceId": "i-d8b55ffb77671619c",
      "LifecycleState": "InService",
      "ProtectedFromScaleIn": false,
      "AvailabilityZoneId": null,
      "ImageId": null,
      "InstanceType": "t3.small",
      "LaunchConfigurationName": null,
      "LaunchTemplate": {
        "LaunchTemplateId": "lt-23f34dc1b39248b03",
        "LaunchTemplateName": "asg-it-mixed",
        "Version": "1"
      },
      "WeightedCapacity": null
    },
    {
      "AvailabilityZone": "us-east-1a",
      "HealthStatus": "Healthy",
      "InstanceId": "i-af76779477707b3e6",
      "LifecycleState": "InService",
      "ProtectedFromScaleIn": false,
      "AvailabilityZoneId": null,
      "ImageId": null,
      "InstanceType": "t3.small",
      "LaunchConfigurationName": null,
      "LaunchTemplate": {
        "LaunchTemplateId": "lt-23f34dc1b39248b03",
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
      "OnDemandPercentageAboveBaseCapacity": 50,
      "SpotAllocationStrategy": "capacity-optimized",
      "SpotInstancePools": null,
      "SpotMaxPrice": null
    },
    "LaunchTemplate": {
      "LaunchTemplateSpecification": {
        "LaunchTemplateId": "lt-23f34dc1b39248b03",
        "LaunchTemplateName": "asg-it-mixed",
        "Version": "$Latest"
      },
      "Overrides": [
        {
          "ImageId": null,
          "InstanceRequirements": null,
          "InstanceType": "t3.small",
          "LaunchTemplateSpecification": null,
          "WeightedCapacity": null
        },
        {
          "ImageId": null,
          "InstanceRequirements": null,
          "InstanceType": "t3.medium",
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