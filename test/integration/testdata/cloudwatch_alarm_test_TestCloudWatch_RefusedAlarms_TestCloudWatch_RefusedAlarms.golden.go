{
  "anomalyOperator": {
    "Status": 400,
    "Code": "InvalidParameterValue",
    "Message": "Invalid value \"GreaterThanUpperThreshold\" for ComparisonOperator, must be one of: GreaterThanOrEqualToThreshold, GreaterThanThreshold, LessThanThreshold, LessThanOrEqualToThreshold"
  },
  "bothStatistics": {
    "Status": 400,
    "Code": "InvalidParameterCombination",
    "Message": "An alarm has either Statistic or ExtendedStatistic"
  },
  "datapointsAbovePeriods": {
    "Status": 400,
    "Code": "InvalidParameterValue",
    "Message": "DatapointsToAlarm must be between 1 and EvaluationPeriods"
  },
  "emptyDimensionValue": {
    "Status": 400,
    "Code": "InvalidParameterValue",
    "Message": "Each of Dimensions requires a Name and a Value"
  },
  "longDescription": {
    "Status": 400,
    "Code": "InvalidParameterValue",
    "Message": "AlarmDescription must not be larger than 1024"
  },
  "longName": {
    "Status": 400,
    "Code": "InvalidParameterValue",
    "Message": "AlarmName must not be larger than 255"
  },
  "mathMoreThanADay": {
    "Status": 400,
    "Code": "InvalidParameterCombination",
    "Message": "Period times EvaluationPeriods must not be more than 86400 seconds"
  },
  "mathOddPeriod": {
    "Status": 400,
    "Code": "InvalidParameterValue",
    "Message": "Period must be 10, 20, 30 or a multiple of 60"
  },
  "moreThanADay": {
    "Status": 400,
    "Code": "InvalidParameterCombination",
    "Message": "Period times EvaluationPeriods must not be more than 86400 seconds"
  },
  "moreThanAWeek": {
    "Status": 400,
    "Code": "InvalidParameterCombination",
    "Message": "Period times EvaluationPeriods must not be more than 604800 seconds"
  },
  "noPeriod": {
    "Status": 400,
    "Code": "MissingParameter",
    "Message": "The parameter Period is required"
  },
  "noStatistic": {
    "Status": 400,
    "Code": "MissingParameter",
    "Message": "The parameter Statistic is required"
  },
  "noThreshold": {
    "Status": 400,
    "Code": "MissingParameter",
    "Message": "The parameter Threshold is required"
  },
  "oddPeriod": {
    "Status": 400,
    "Code": "InvalidParameterValue",
    "Message": "Period must be 10, 20, 30 or a multiple of 60"
  },
  "sixAlarmActions": {
    "Status": 400,
    "Code": "InvalidParameterValue",
    "Message": "AlarmActions must not be larger than 5"
  },
  "sixInsufficientDataActions": {
    "Status": 400,
    "Code": "InvalidParameterValue",
    "Message": "InsufficientDataActions must not be larger than 5"
  },
  "sixOKActions": {
    "Status": 400,
    "Code": "InvalidParameterValue",
    "Message": "OKActions must not be larger than 5"
  },
  "thresholdNotANumber": {
    "Status": 400,
    "Code": "InvalidParameterValue",
    "Message": "Threshold must be a finite number"
  },
  "tooManyTags": {
    "Status": 400,
    "Code": "InvalidParameterValue",
    "Message": "Tags must not be larger than 50"
  },
  "unknownExtendedStatistic": {
    "Status": 400,
    "Code": "InvalidParameterValue",
    "Message": "Invalid ExtendedStatistic \"q99\""
  },
  "unknownLowSampleTreatment": {
    "Status": 400,
    "Code": "InvalidParameterValue",
    "Message": "Invalid value \"maybe\" for EvaluateLowSampleCountPercentile, must be one of: evaluate, ignore"
  },
  "unknownOperator": {
    "Status": 400,
    "Code": "InvalidParameterValue",
    "Message": "Invalid value \"Bigger\" for ComparisonOperator, must be one of: GreaterThanOrEqualToThreshold, GreaterThanThreshold, LessThanThreshold, LessThanOrEqualToThreshold"
  },
  "unknownStatistic": {
    "Status": 400,
    "Code": "InvalidParameterValue",
    "Message": "Invalid value \"Median\" for Statistic, must be one of: SampleCount, Average, Sum, Minimum, Maximum"
  },
  "unknownTreatMissingData": {
    "Status": 400,
    "Code": "InvalidParameterValue",
    "Message": "Invalid value \"sometimes\" for TreatMissingData, must be one of: breaching, notBreaching, ignore, missing"
  },
  "unknownUnit": {
    "Status": 400,
    "Code": "InvalidParameterValue",
    "Message": "Invalid value \"Apples\" for Unit, must be one of: Seconds, Microseconds, Milliseconds, Bytes, Kilobytes, Megabytes, Gigabytes, Terabytes, Bits, Kilobits, Megabits, Gigabits, Terabits, Percent, Count, Bytes/Second, Kilobytes/Second, Megabytes/Second, Gigabytes/Second, Terabytes/Second, Bits/Second, Kilobits/Second, Megabits/Second, Gigabits/Second, Terabits/Second, Count/Second, None"
  },
  "zeroDatapointsToAlarm": {
    "Status": 400,
    "Code": "InvalidParameterValue",
    "Message": "DatapointsToAlarm must be between 1 and EvaluationPeriods"
  },
  "zeroEvaluationPeriods": {
    "Status": 400,
    "Code": "InvalidParameterValue",
    "Message": "EvaluationPeriods must be at least 1"
  }
}