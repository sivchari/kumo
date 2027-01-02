{
  "alarms": {
    "Alarms": [
      {
        "ActionsEnabled": true,
        "AlarmArn": "arn:aws:cloudwatch:us-east-1:000000000000:alarm:query-protocol-alarm",
        "AlarmDescription": "123",
        "AlarmName": "query-protocol-alarm",
        "ComparisonOperator": "GreaterThanOrEqualToThreshold",
        "EvaluationPeriods": 1,
        "MetricName": "Latency",
        "Namespace": "Kumo/QueryProtocol",
        "Period": 60,
        "StateReason": "test",
        "StateValue": "ALARM",
        "Statistic": "Sum",
        "Threshold": 1
      }
    ]
  },
  "history": {
    "Items": [
      {
        "HistoryItemType": "StateUpdate",
        "HistorySummary": "Alarm updated from INSUFFICIENT_DATA to ALARM"
      }
    ]
  },
  "tags": {
    "Tags": [
      {
        "Key": "cost-center",
        "Value": "4200"
      }
    ]
  }
}