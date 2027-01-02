{
  "alarms": [
    {
      "ActionsEnabled": true,
      "AlarmActions": null,
      "AlarmArn": "arn:aws:cloudwatch:us-east-1:000000000000:alarm:test-math-alarm",
      "AlarmConfigurationUpdatedTimestamp": "2027-01-02T17:36:16.388+09:00",
      "AlarmDescription": null,
      "AlarmName": "test-math-alarm",
      "ComparisonOperator": "GreaterThanThreshold",
      "DatapointsToAlarm": null,
      "Dimensions": null,
      "EvaluateLowSampleCountPercentile": null,
      "EvaluationPeriods": 1,
      "EvaluationState": "",
      "ExtendedStatistic": null,
      "InsufficientDataActions": null,
      "MetricName": null,
      "Metrics": [
        {
          "Id": "errors",
          "AccountId": null,
          "Expression": null,
          "Label": null,
          "MetricStat": {
            "Metric": {
              "Dimensions": [
                {
                  "Name": "Host",
                  "Value": "a"
                }
              ],
              "MetricName": "Errors",
              "Namespace": "Kumo/MathAlarm"
            },
            "Period": 60,
            "Stat": "Sum",
            "Unit": ""
          },
          "Period": null,
          "ReturnData": false
        },
        {
          "Id": "requests",
          "AccountId": null,
          "Expression": null,
          "Label": null,
          "MetricStat": {
            "Metric": {
              "Dimensions": [
                {
                  "Name": "Host",
                  "Value": "a"
                }
              ],
              "MetricName": "Requests",
              "Namespace": "Kumo/MathAlarm"
            },
            "Period": 60,
            "Stat": "Sum",
            "Unit": ""
          },
          "Period": null,
          "ReturnData": false
        },
        {
          "Id": "rate",
          "AccountId": null,
          "Expression": "100 * errors / requests",
          "Label": "error rate",
          "MetricStat": null,
          "Period": null,
          "ReturnData": null
        }
      ],
      "Namespace": null,
      "OKActions": null,
      "Period": null,
      "StateReason": "Unchecked: Initial alarm creation",
      "StateReasonData": null,
      "StateTransitionedTimestamp": null,
      "StateUpdatedTimestamp": "2027-01-02T17:36:16.388+09:00",
      "StateValue": "INSUFFICIENT_DATA",
      "Statistic": "",
      "Threshold": 5,
      "ThresholdMetricId": null,
      "TreatMissingData": null,
      "Unit": ""
    }
  ],
  "queryMetrics": [
    {
      "ID": "errors",
      "Expression": "",
      "Label": "",
      "ReturnData": "false",
      "MetricName": "Errors",
      "Dimension": "a",
      "Period": 60,
      "Stat": "Sum"
    },
    {
      "ID": "requests",
      "Expression": "",
      "Label": "",
      "ReturnData": "false",
      "MetricName": "Requests",
      "Dimension": "a",
      "Period": 60,
      "Stat": "Sum"
    },
    {
      "ID": "rate",
      "Expression": "100 * errors / requests",
      "Label": "error rate",
      "ReturnData": "",
      "MetricName": "",
      "Dimension": "",
      "Period": 0,
      "Stat": ""
    }
  ]
}