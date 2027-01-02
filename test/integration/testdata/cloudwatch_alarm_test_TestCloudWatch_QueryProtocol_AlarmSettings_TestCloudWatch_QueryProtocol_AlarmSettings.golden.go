[
  {
    "Dimensions": [
      {
        "Name": "Host",
        "Value": "7"
      }
    ],
    "AlarmActions": [
      "arn:aws:sns:us-east-1:000000000000:test-query-alarm"
    ],
    "OKActions": [
      "arn:aws:sns:us-east-1:000000000000:test-query-ok"
    ],
    "InsufficientDataActions": [
      "arn:aws:sns:us-east-1:000000000000:test-query-insufficient"
    ],
    "TreatMissingData": "ignore",
    "DatapointsToAlarm": 1,
    "ExtendedStatistic": "p50",
    "Unit": "Seconds",
    "EvaluateLowSampleCountPercentile": "evaluate"
  }
]