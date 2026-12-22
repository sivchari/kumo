{
  "Source": "test.retry.not_retryable",
  "DetailType": "OrderCreated",
  "Detail": {
    "orderId": "o-1"
  },
  "MessageGroupID": "",
  "Attributes": {
    "ERROR_CODE": "String:ERROR_FROM_TARGET",
    "ERROR_MESSAGE": "String:Bad Request",
    "RETRY_ATTEMPTS": "Number:0",
    "RULE_ARN": "String:arn:aws:events:us-east-1:000000000000:rule/eb-retry-not-retryable-bus/eb-retry-not-retryable-rule",
    "TARGET_ARN": "String:arn:aws:events:us-east-1:000000000000:api-destination/eb-retry-not-retryable"
  }
}