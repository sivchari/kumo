{
  "alarmAfterUpdate": [
    "ALARM",
    "breached",
    2
  ],
  "counts": {
    "afterDelete": 6,
    "aroundNow": 4,
    "composite": 0,
    "contributor": 0,
    "endedBefore": 0,
    "otherAlarm": 0,
    "startsLater": 0,
    "stateUpdates": 2
  },
  "firstPage": [
    {
      "Type": "StateUpdate",
      "Summary": "Alarm updated from ALARM to OK",
      "Data": {
        "newState": {
          "stateReason": "recovered",
          "stateValue": "OK"
        },
        "oldState": {
          "stateReason": "breached",
          "stateValue": "ALARM"
        },
        "version": "1.0"
      }
    }
  ],
  "history": [
    {
      "Type": "ConfigurationUpdate",
      "Summary": "Alarm \"test-alarm-state\" created",
      "Data": {
        "createdAlarm": {
          "actionsEnabled": true,
          "alarmActions": [],
          "alarmArn": "arn:aws:cloudwatch:us-east-1:000000000000:alarm:test-alarm-state",
          "alarmConfigurationUpdatedTimestamp": "2027-01-02T06:30:05.243+0000",
          "alarmName": "test-alarm-state",
          "comparisonOperator": "GreaterThanOrEqualToThreshold",
          "dimensions": [],
          "evaluationPeriods": 1,
          "metricName": "Errors",
          "namespace": "Kumo/Alarms",
          "okactions": [],
          "period": 60,
          "statistic": "Sum",
          "threshold": 1
        },
        "type": "Create",
        "version": "1.0"
      }
    },
    {
      "Type": "StateUpdate",
      "Summary": "Alarm updated from INSUFFICIENT_DATA to ALARM",
      "Data": {
        "newState": {
          "stateReason": "breached",
          "stateValue": "ALARM"
        },
        "oldState": {
          "stateReason": "Unchecked: Initial alarm creation",
          "stateValue": "INSUFFICIENT_DATA"
        },
        "version": "1.0"
      }
    },
    {
      "Type": "ConfigurationUpdate",
      "Summary": "Alarm \"test-alarm-state\" updated",
      "Data": {
        "type": "Update",
        "updatedAlarm": {
          "actionsEnabled": true,
          "alarmActions": [],
          "alarmArn": "arn:aws:cloudwatch:us-east-1:000000000000:alarm:test-alarm-state",
          "alarmConfigurationUpdatedTimestamp": "2027-01-02T06:30:05.244+0000",
          "alarmName": "test-alarm-state",
          "comparisonOperator": "GreaterThanOrEqualToThreshold",
          "dimensions": [],
          "evaluationPeriods": 1,
          "metricName": "Errors",
          "namespace": "Kumo/Alarms",
          "okactions": [],
          "period": 60,
          "statistic": "Sum",
          "threshold": 2
        },
        "version": "1.0"
      }
    },
    {
      "Type": "StateUpdate",
      "Summary": "Alarm updated from ALARM to OK",
      "Data": {
        "newState": {
          "stateReason": "recovered",
          "stateValue": "OK"
        },
        "oldState": {
          "stateReason": "breached",
          "stateValue": "ALARM"
        },
        "version": "1.0"
      }
    }
  ],
  "secondPage": [
    {
      "Type": "ConfigurationUpdate",
      "Summary": "Alarm \"test-alarm-state\" updated",
      "Data": {
        "type": "Update",
        "updatedAlarm": {
          "actionsEnabled": true,
          "alarmActions": [],
          "alarmArn": "arn:aws:cloudwatch:us-east-1:000000000000:alarm:test-alarm-state",
          "alarmConfigurationUpdatedTimestamp": "2027-01-02T06:30:05.244+0000",
          "alarmName": "test-alarm-state",
          "comparisonOperator": "GreaterThanOrEqualToThreshold",
          "dimensions": [],
          "evaluationPeriods": 1,
          "metricName": "Errors",
          "namespace": "Kumo/Alarms",
          "okactions": [],
          "period": 60,
          "statistic": "Sum",
          "threshold": 2
        },
        "version": "1.0"
      }
    }
  ]
}