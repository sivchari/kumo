{
  "countsOfOtherSize": {
    "Status": 400,
    "Code": "InvalidParameterValue",
    "Message": "The parameters MetricData.member.1.Values and MetricData.member.1.Counts must be of the same size"
  },
  "countsWithoutValues": {
    "Status": 400,
    "Code": "InvalidParameterCombination",
    "Message": "The parameter MetricData.member.1.Counts requires MetricData.member.1.Values"
  },
  "emptyDimension": {
    "Status": 400,
    "Code": "InvalidParameterValue",
    "Message": "Each of MetricData.member.1.Dimensions requires a Name and a Value"
  },
  "emptyStatisticSet": {
    "Status": 400,
    "Code": "InvalidParameterValue",
    "Message": "The parameter MetricData.member.1.StatisticValues.SampleCount must be greater than 0"
  },
  "endBeforeStart": {
    "Status": 400,
    "Code": "InvalidParameterValue",
    "Message": "The parameter StartTime must be less than the parameter EndTime"
  },
  "historyMaxRecords": {
    "Status": 400,
    "Code": "InvalidParameterValue",
    "Message": "MaxRecords must be between 1 and 100"
  },
  "historyNextToken": {
    "Status": 400,
    "Code": "InvalidNextToken",
    "Message": "The service couldn't process the NextToken"
  },
  "historyScanBy": {
    "Status": 400,
    "Code": "InvalidParameterValue",
    "Message": "Invalid value \"Sideways\" for ScanBy, must be one of: TimestampDescending, TimestampAscending"
  },
  "idNotLowercase": {
    "Status": 400,
    "Code": "InvalidParameterValue",
    "Message": "The parameter MetricDataQueries.member.1.Id must start with a lowercase letter and hold only letters, numbers and underscores"
  },
  "idUsedTwice": {
    "Status": 400,
    "Code": "InvalidParameterValue",
    "Message": "The Id \"e1\" is used by more than one query"
  },
  "listNextToken": {
    "Status": 400,
    "Code": "InvalidNextToken",
    "Message": "The service couldn't process the NextToken"
  },
  "listRecentlyActive": {
    "Status": 400,
    "Code": "InvalidParameterValue",
    "Message": "The parameter RecentlyActive must be PT3H"
  },
  "noStatistics": {
    "Status": 400,
    "Code": "MissingParameter",
    "Message": "One of the parameters Statistics and ExtendedStatistics is required"
  },
  "period": {
    "Status": 400,
    "Code": "InvalidParameterValue",
    "Message": "The parameter Period must be 1, 5, 10, 20, 30 or a multiple of 60"
  },
  "repeatedDimension": {
    "Status": 400,
    "Code": "InvalidParameterValue",
    "Message": "MetricData.member.1.Dimensions holds the dimension \"Host\" twice"
  },
  "scalarResult": {
    "Status": 400,
    "Code": "ValidationError",
    "Message": "Error in expression \"e1\": the result must be a time series or an array of time series"
  },
  "search": {
    "Status": 400,
    "Code": "ValidationError",
    "Message": "Error in expression \"e1\": the function SEARCH is not supported"
  },
  "setStateOfMissingAlarm": {
    "Status": 404,
    "Code": "ResourceNotFound",
    "Message": "Alarm test-no-such-alarm does not exist"
  },
  "storageResolution": {
    "Status": 400,
    "Code": "InvalidParameterValue",
    "Message": "The parameter MetricData.member.1.StorageResolution must be 1 or 60"
  },
  "tooFarAhead": {
    "Status": 400,
    "Code": "InvalidParameterValue",
    "Message": "The parameter MetricData.member.1.Timestamp must specify a time no more than two hours in the future"
  },
  "tooManyData": {
    "Status": 400,
    "Code": "InvalidParameterValue",
    "Message": "The collection MetricData must not have a size greater than 1000"
  },
  "tooManyDatapoints": {
    "Status": 400,
    "Code": "InvalidParameterCombination",
    "Message": "You have requested up to 1441 datapoints, which exceeds the limit of 1440. You may reduce the datapoints requested by increasing Period, or decreasing the time range."
  },
  "tooManyValues": {
    "Status": 400,
    "Code": "InvalidParameterValue",
    "Message": "The collection MetricData.member.1.Values must not have a size greater than 150"
  },
  "tooOld": {
    "Status": 400,
    "Code": "InvalidParameterValue",
    "Message": "The parameter MetricData.member.1.Timestamp must specify a time within the past two weeks"
  },
  "trimmedMean": {
    "Status": 400,
    "Code": "InvalidParameterValue",
    "Message": "Unsupported extended statistic \"tm99\": only percentiles (p0 to p100) are computed"
  },
  "unit": {
    "Status": 400,
    "Code": "InvalidParameterValue",
    "Message": "Invalid value \"Parsecs\" for MetricData.member.1.Unit, must be one of: Seconds, Microseconds, Milliseconds, Bytes, Kilobytes, Megabytes, Gigabytes, Terabytes, Bits, Kilobits, Megabits, Gigabits, Terabits, Percent, Count, Bytes/Second, Kilobytes/Second, Megabytes/Second, Gigabytes/Second, Terabytes/Second, Bits/Second, Kilobits/Second, Megabits/Second, Gigabits/Second, Terabits/Second, Count/Second, None"
  },
  "valueAndValues": {
    "Status": 400,
    "Code": "InvalidParameterCombination",
    "Message": "Only one of MetricData.member.1.Value, .Values and .StatisticValues can be set"
  }
}