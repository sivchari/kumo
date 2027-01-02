{
  "afterDelete": [],
  "byName": [
    {
      "ActionsEnabled": false,
      "AlarmActions": [
        "arn:aws:sns:us-east-1:000000000000:test-describe-alarm"
      ],
      "AlarmArn": "arn:aws:cloudwatch:us-east-1:000000000000:alarm:test-describe-alarms-full",
      "AlarmConfigurationUpdatedTimestamp": "2027-01-02T15:28:41.923+09:00",
      "AlarmDescription": "latency is high",
      "AlarmName": "test-describe-alarms-full",
      "ComparisonOperator": "GreaterThanThreshold",
      "DatapointsToAlarm": null,
      "Dimensions": [
        {
          "Name": "Host",
          "Value": "a"
        }
      ],
      "EvaluateLowSampleCountPercentile": null,
      "EvaluationPeriods": 3,
      "EvaluationState": "",
      "ExtendedStatistic": null,
      "InsufficientDataActions": null,
      "MetricName": "Latency",
      "Metrics": null,
      "Namespace": "Kumo/Alarms",
      "OKActions": [
        "arn:aws:sns:us-east-1:000000000000:test-describe-ok"
      ],
      "Period": 300,
      "StateReason": "Unchecked: Initial alarm creation",
      "StateReasonData": null,
      "StateTransitionedTimestamp": null,
      "StateUpdatedTimestamp": "2027-01-02T15:28:41.923+09:00",
      "StateValue": "INSUFFICIENT_DATA",
      "Statistic": "Average",
      "Threshold": 90.5,
      "ThresholdMetricId": null,
      "TreatMissingData": null,
      "Unit": ""
    }
  ],
  "byPrefix": [
    "test-describe-alarms-full",
    "test-describe-alarms-minimal"
  ],
  "inAlarmState": [
    "test-describe-alarms-minimal"
  ],
  "maxRecords1": 1
}