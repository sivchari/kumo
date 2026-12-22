{
  "Source": "test.retry.retries_exhausted",
  "DetailType": "OrderCreated",
  "Detail": {
    "orderId": "o-1"
  },
  "MessageGroupID": "",
  "Attributes": {
    "ERROR_CODE": "String:ERROR_FROM_TARGET",
    "ERROR_MESSAGE": "String:Internal Server Error",
    "EXHAUSTED_RETRY_CONDITION": "String:MaximumRetryAttempts",
    "RETRY_ATTEMPTS": "Number:2",
    "RULE_ARN": "String:arn:aws:events:us-east-1:000000000000:rule/eb-retry-retries-exhausted-bus/eb-retry-retries-exhausted-rule",
    "TARGET_ARN": "String:arn:aws:events:us-east-1:000000000000:api-destination/eb-retry-retries-exhausted"
  }
}