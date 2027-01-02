{
  "alarms": {
    "MetricAlarms": [
      {
        "ActionsEnabled": true,
        "ComparisonOperator": "GreaterThanOrEqualToThreshold",
        "EvaluationPeriods": 1,
        "MetricName": "ConsoleLoginFailure",
        "Namespace": "Kumo/JSONProtocol",
        "Period": 60,
        "StateReason": "test",
        "StateValue": "ALARM",
        "Statistic": "Sum",
        "Threshold": 1
      }
    ]
  },
  "deleted": {
    "MetricAlarms": []
  },
  "history": {
    "AlarmHistoryItems": [
      {
        "AlarmType": "MetricAlarm",
        "HistoryData": "{\"version\":\"1.0\",\"oldState\":{\"stateValue\":\"INSUFFICIENT_DATA\",\"stateReason\":\"Unchecked: Initial alarm creation\"},\"newState\":{\"stateValue\":\"ALARM\",\"stateReason\":\"test\"}}",
        "HistoryItemType": "StateUpdate",
        "HistorySummary": "Alarm updated from INSUFFICIENT_DATA to ALARM"
      }
    ]
  },
  "missingAlarm": {
    "body": {
      "__type": "ResourceNotFound",
      "message": "Alarm json-protocol-missing does not exist"
    },
    "queryError": "ResourceNotFound;Sender",
    "status": 404
  },
  "tags": {
    "Tags": [
      {
        "Key": "env",
        "Value": "test"
      }
    ]
  }
}