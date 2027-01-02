{
  "alarm": {
    "ActionsEnabled": true,
    "AlarmActions": null,
    "AlarmArn": "arn:aws:cloudwatch:us-east-1:000000000000:alarm:test-alarm-settings",
    "AlarmConfigurationUpdatedTimestamp": "2027-01-02T17:31:53.289+09:00",
    "AlarmDescription": null,
    "AlarmName": "test-alarm-settings",
    "ComparisonOperator": "GreaterThanThreshold",
    "DatapointsToAlarm": 2,
    "Dimensions": null,
    "EvaluateLowSampleCountPercentile": "ignore",
    "EvaluationPeriods": 3,
    "EvaluationState": "",
    "ExtendedStatistic": "p99",
    "InsufficientDataActions": [
      "arn:aws:sns:us-east-1:000000000000:test-alarm-insufficient"
    ],
    "MetricName": "Latency",
    "Metrics": null,
    "Namespace": "Kumo/AlarmSettings",
    "OKActions": null,
    "Period": 60,
    "StateReason": "Unchecked: Initial alarm creation",
    "StateReasonData": null,
    "StateTransitionedTimestamp": null,
    "StateUpdatedTimestamp": "2027-01-02T17:31:53.288+09:00",
    "StateValue": "INSUFFICIENT_DATA",
    "Statistic": "",
    "Threshold": 100,
    "ThresholdMetricId": null,
    "TreatMissingData": "notBreaching",
    "Unit": "Milliseconds"
  },
  "tags": [
    {
      "Key": "Team",
      "Value": "platform"
    }
  ]
}