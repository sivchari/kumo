{
  "AutoScalingGroupName": "asg-it-lt-versions",
  "AvailabilityZones": [
    "us-east-1a"
  ],
  "CreatedTime": "2026-12-24T05:00:50.43Z",
  "DefaultCooldown": 300,
  "DesiredCapacity": 3,
  "HealthCheckType": "EC2",
  "MaxSize": 8,
  "MinSize": 0,
  "AutoScalingGroupARN": "arn:aws:autoscaling:us-east-1:000000000000:autoScalingGroup:753df56b-38c0-47dc-9bd7-a0b84fb80448:autoScalingGroupName/asg-it-lt-versions",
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
      "InstanceId": "i-bccf12b04956d6765",
      "LifecycleState": "InService",
      "ProtectedFromScaleIn": false,
      "AvailabilityZoneId": null,
      "ImageId": null,
      "InstanceType": "t3.micro",
      "LaunchConfigurationName": null,
      "LaunchTemplate": {
        "LaunchTemplateId": "lt-f24e1bfed5241ffd2",
        "LaunchTemplateName": "asg-it-lt-versions",
        "Version": "1"
      },
      "WeightedCapacity": null
    },
    {
      "AvailabilityZone": "us-east-1a",
      "HealthStatus": "Healthy",
      "InstanceId": "i-0335924bf2d79d048",
      "LifecycleState": "InService",
      "ProtectedFromScaleIn": false,
      "AvailabilityZoneId": null,
      "ImageId": null,
      "InstanceType": "t3.micro",
      "LaunchConfigurationName": null,
      "LaunchTemplate": {
        "LaunchTemplateId": "lt-f24e1bfed5241ffd2",
        "LaunchTemplateName": "asg-it-lt-versions",
        "Version": "1"
      },
      "WeightedCapacity": null
    },
    {
      "AvailabilityZone": "us-east-1a",
      "HealthStatus": "Healthy",
      "InstanceId": "i-d5a6fdd4cf1e68829",
      "LifecycleState": "InService",
      "ProtectedFromScaleIn": false,
      "AvailabilityZoneId": null,
      "ImageId": null,
      "InstanceType": "t3.small",
      "LaunchConfigurationName": null,
      "LaunchTemplate": {
        "LaunchTemplateId": "lt-f24e1bfed5241ffd2",
        "LaunchTemplateName": "asg-it-lt-versions",
        "Version": "2"
      },
      "WeightedCapacity": null
    }
  ],
  "LaunchConfigurationName": null,
  "LaunchTemplate": {
    "LaunchTemplateId": "lt-f24e1bfed5241ffd2",
    "LaunchTemplateName": "asg-it-lt-versions",
    "Version": "$Latest"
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
  "Tags": [
    {
      "Key": "Name",
      "PropagateAtLaunch": true,
      "ResourceId": "asg-it-lt-versions",
      "ResourceType": "auto-scaling-group",
      "Value": "web"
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