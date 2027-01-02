{
  "namesAndPrefix": {
    "Status": 400,
    "Code": "InvalidParameterCombination",
    "Message": "AlarmNames and AlarmNamePrefix cannot be specified together"
  },
  "tooManyNames": {
    "Status": 400,
    "Code": "InvalidParameterValue",
    "Message": "AlarmNames must not hold more than 100 names"
  },
  "tooManyRecords": {
    "Status": 400,
    "Code": "InvalidParameterValue",
    "Message": "MaxRecords must be between 1 and 100"
  },
  "unknownAlarmType": {
    "Status": 400,
    "Code": "InvalidParameterValue",
    "Message": "Invalid value \"AnomalyAlarm\" for AlarmTypes, must be one of: CompositeAlarm, MetricAlarm, LogAlarm"
  },
  "unknownState": {
    "Status": 400,
    "Code": "InvalidParameterValue",
    "Message": "Invalid value \"BROKEN\" for StateValue, must be one of: OK, ALARM, INSUFFICIENT_DATA"
  },
  "unusableNextToken": {
    "Status": 400,
    "Code": "InvalidNextToken",
    "Message": "The service couldn't process the NextToken"
  },
  "zeroRecords": {
    "Status": 400,
    "Code": "InvalidParameterValue",
    "Message": "MaxRecords must be between 1 and 100"
  }
}