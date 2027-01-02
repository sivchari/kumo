{
  "dimensionsAndMetrics": {
    "Status": 400,
    "Code": "InvalidParameterCombination",
    "Message": "An alarm has either Metrics or Dimensions"
  },
  "duplicateId": {
    "Status": 400,
    "Code": "InvalidParameterValue",
    "Message": "The Id \"errors\" is used by more than one query"
  },
  "elevenExpressions": {
    "Status": 400,
    "Code": "InvalidParameterValue",
    "Message": "Metrics can hold 10 metrics and 10 expressions"
  },
  "elevenMetrics": {
    "Status": 400,
    "Code": "InvalidParameterValue",
    "Message": "Metrics can hold 10 metrics and 10 expressions"
  },
  "extendedStatisticAndMetrics": {
    "Status": 400,
    "Code": "InvalidParameterCombination",
    "Message": "An alarm has either Metrics or ExtendedStatistic"
  },
  "metricNameAndMetrics": {
    "Status": 400,
    "Code": "InvalidParameterCombination",
    "Message": "An alarm has either Metrics or MetricName"
  },
  "namespaceAndMetrics": {
    "Status": 400,
    "Code": "InvalidParameterCombination",
    "Message": "An alarm has either Metrics or Namespace"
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
  "statisticAndMetrics": {
    "Status": 400,
    "Code": "InvalidParameterCombination",
    "Message": "An alarm has either Metrics or Statistic"
  },
  "twoReturned": {
    "Status": 400,
    "Code": "ValidationError",
    "Message": "Exactly one element of the metrics list should return data."
  },
  "unitAndMetrics": {
    "Status": 400,
    "Code": "InvalidParameterCombination",
    "Message": "An alarm has either Metrics or Unit"
  },
  "unknownId": {
    "Status": 400,
    "Code": "ValidationError",
    "Message": "Error in expression \"rate\": no query has the Id \"missing\""
  }
}