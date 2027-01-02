{
  "metricNameAndMetrics": {
    "Status": 400,
    "Code": "InvalidParameterCombination",
    "Message": "An alarm has either Metrics or MetricName"
  },
  "noneReturned": {
    "Status": 400,
    "Code": "ValidationError",
    "Message": "Exactly one element of the metrics list should return data."
  },
  "periodAndMetrics": {
    "Status": 400,
    "Code": "InvalidParameterCombination",
    "Message": "An alarm has either Metrics or Period"
  },
  "scalar": {
    "Status": 400,
    "Code": "ValidationError",
    "Message": "Error in expression \"rate\": the result must be a time series or an array of time series"
  },
  "search": {
    "Status": 400,
    "Code": "ValidationError",
    "Message": "Error in expression \"rate\": the function SEARCH is not supported"
  },
  "severalSeries": {
    "Status": 400,
    "Code": "ValidationError",
    "Message": "The expression of an alarm must return a single time series"
  },
  "twoReturned": {
    "Status": 400,
    "Code": "ValidationError",
    "Message": "Exactly one element of the metrics list should return data."
  },
  "unknownId": {
    "Status": 400,
    "Code": "ValidationError",
    "Message": "Error in expression \"rate\": no query has the Id \"missing\""
  }
}