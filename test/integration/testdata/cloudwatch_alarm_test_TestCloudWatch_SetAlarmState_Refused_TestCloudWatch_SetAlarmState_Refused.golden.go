{
  "emptyAlarmName": {
    "Status": 400,
    "Code": "MissingParameter",
    "Message": "The parameter AlarmName is required"
  },
  "longReason": {
    "Status": 400,
    "Code": "InvalidParameterValue",
    "Message": "StateReason must not be longer than 1023"
  },
  "longReasonData": {
    "Status": 400,
    "Code": "InvalidParameterValue",
    "Message": "StateReasonData must not be longer than 4000"
  },
  "reasonDataNotJSON": {
    "Status": 400,
    "Code": "InvalidFormat",
    "Message": "StateReasonData must be a JSON object or array"
  },
  "reasonDataScalar": {
    "Status": 400,
    "Code": "InvalidFormat",
    "Message": "StateReasonData must be a JSON object or array"
  },
  "unknownState": {
    "Status": 400,
    "Code": "InvalidParameterValue",
    "Message": "Invalid value \"BROKEN\" for StateValue, must be one of: OK, ALARM, INSUFFICIENT_DATA"
  }
}