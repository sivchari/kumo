{
  "Source": "test.retry.retry_after_seconds",
  "DetailType": "OrderCreated",
  "Detail": {
    "orderId": "o-1"
  },
  "MessageGroupID": "",
  "Attributes": {
    "ERROR_CODE": "String:THROTTLING",
    "ERROR_MESSAGE": "String:Too Many Requests",
    "EXHAUSTED_RETRY_CONDITION": "String:MaximumRetryAttempts",
    "RETRY_ATTEMPTS": "Number:1",
    "RULE_ARN": "String:arn:aws:events:us-east-1:000000000000:rule/eb-retry-retry-after-seconds-bus/eb-retry-retry-after-seconds-rule",
    "TARGET_ARN": "String:arn:aws:events:us-east-1:000000000000:api-destination/eb-retry-retry-after-seconds"
  }
}