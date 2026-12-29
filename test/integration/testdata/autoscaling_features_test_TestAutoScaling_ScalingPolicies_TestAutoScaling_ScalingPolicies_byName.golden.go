{
  "NextToken": null,
  "ScalingPolicies": [
    {
      "AdjustmentType": "PercentChangeInCapacity",
      "Alarms": null,
      "AutoScalingGroupName": "asg-it-policy",
      "Cooldown": null,
      "Enabled": true,
      "EstimatedInstanceWarmup": null,
      "MetricAggregationType": "Average",
      "MinAdjustmentMagnitude": 3,
      "MinAdjustmentStep": 3,
      "PolicyARN": "arn:aws:autoscaling:us-east-1:000000000000:scalingPolicy:b0fa41ad-d42a-4ec3-896f-3a909b8174b0:autoScalingGroupName/asg-it-policy:policyName/minimum",
      "PolicyName": "minimum",
      "PolicyType": "StepScaling",
      "PredictiveScalingConfiguration": null,
      "ScalingAdjustment": null,
      "StepAdjustments": [
        {
          "ScalingAdjustment": -10,
          "MetricIntervalLowerBound": 0,
          "MetricIntervalUpperBound": null
        }
      ],
      "TargetTrackingConfiguration": null
    }
  ],
  "ResultMetadata": {}
}