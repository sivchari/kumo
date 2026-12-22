{
  "Source": "test.retry.retry_after_negative",
  "DetailType": "OrderCreated",
  "Detail": {
    "orderId": "o-1"
  },
  "MessageGroupID": "",
  "Attributes": {
    "ERROR_CODE": "String:ERROR_FROM_TARGET",
    "ERROR_MESSAGE": "String:Service Unavailable",
    "RETRY_ATTEMPTS": "Number:0",
    "RULE_ARN": "String:arn:aws:events:us-east-1:000000000000:rule/eb-retry-retry-after-negative-bus/eb-retry-retry-after-negative-rule",
    "TARGET_ARN": "String:arn:aws:events:us-east-1:000000000000:api-destination/eb-retry-retry-after-negative"
  }
}