{
  "NextToken": null,
  "ScalingPolicies": [
    {
      "AdjustmentType": "ChangeInCapacity",
      "Alarms": null,
      "AutoScalingGroupName": "asg-it-policy",
      "Cooldown": 600,
      "Enabled": true,
      "EstimatedInstanceWarmup": null,
      "MetricAggregationType": null,
      "MinAdjustmentMagnitude": null,
      "MinAdjustmentStep": null,
      "PolicyARN": "arn:aws:autoscaling:us-east-1:000000000000:scalingPolicy:06ea867a-c8b6-415b-b7cf-91b3d536f610:autoScalingGroupName/asg-it-policy:policyName/simple",
      "PolicyName": "simple",
      "PolicyType": "SimpleScaling",
      "PredictiveScalingConfiguration": null,
      "ScalingAdjustment": 1,
      "StepAdjustments": [],
      "TargetTrackingConfiguration": null
    },
    {
      "AdjustmentType": "PercentChangeInCapacity",
      "Alarms": null,
      "AutoScalingGroupName": "asg-it-policy",
      "Cooldown": null,
      "Enabled": true,
      "EstimatedInstanceWarmup": null,
      "MetricAggregationType": "Average",
      "MinAdjustmentMagnitude": 2,
      "MinAdjustmentStep": null,
      "PolicyARN": "arn:aws:autoscaling:us-east-1:000000000000:scalingPolicy:68b364d1-5a46-4a1f-afcc-b8b8945cda33:autoScalingGroupName/asg-it-policy:policyName/step",
      "PolicyName": "step",
      "PolicyType": "StepScaling",
      "PredictiveScalingConfiguration": null,
      "ScalingAdjustment": null,
      "StepAdjustments": [
        {
          "ScalingAdjustment": 10,
          "MetricIntervalLowerBound": 0,
          "MetricIntervalUpperBound": 20
        },
        {
          "ScalingAdjustment": 100,
          "MetricIntervalLowerBound": 20,
          "MetricIntervalUpperBound": null
        }
      ],
      "TargetTrackingConfiguration": null
    },
    {
      "AdjustmentType": null,
      "Alarms": null,
      "AutoScalingGroupName": "asg-it-policy",
      "Cooldown": null,
      "Enabled": true,
      "EstimatedInstanceWarmup": null,
      "MetricAggregationType": null,
      "MinAdjustmentMagnitude": null,
      "MinAdjustmentStep": null,
      "PolicyARN": "arn:aws:autoscaling:us-east-1:000000000000:scalingPolicy:6410c4b8-a38a-47f2-b676-eed7a06b664e:autoScalingGroupName/asg-it-policy:policyName/tracking",
      "PolicyName": "tracking",
      "PolicyType": "TargetTrackingScaling",
      "PredictiveScalingConfiguration": null,
      "ScalingAdjustment": null,
      "StepAdjustments": [],
      "TargetTrackingConfiguration": {
        "TargetValue": 50,
        "CustomizedMetricSpecification": null,
        "DisableScaleIn": false,
        "PredefinedMetricSpecification": {
          "PredefinedMetricType": "ASGAverageCPUUtilization",
          "ResourceLabel": null
        }
      }
    }
  ],
  "ResultMetadata": {}
}