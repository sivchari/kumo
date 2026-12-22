{
  "Source": "test.retry.no_retries_allowed",
  "DetailType": "OrderCreated",
  "Detail": {
    "orderId": "o-1"
  },
  "MessageGroupID": "",
  "Attributes": {
    "ERROR_CODE": "String:THROTTLING",
    "ERROR_MESSAGE": "String:Too Many Requests",
    "EXHAUSTED_RETRY_CONDITION": "String:MaximumRetryAttempts",
    "RETRY_ATTEMPTS": "Number:0",
    "RULE_ARN": "String:arn:aws:events:us-east-1:000000000000:rule/eb-retry-no-retries-allowed-bus/eb-retry-no-retries-allowed-rule",
    "TARGET_ARN": "String:arn:aws:events:us-east-1:000000000000:api-destination/eb-retry-no-retries-allowed"
  }
}