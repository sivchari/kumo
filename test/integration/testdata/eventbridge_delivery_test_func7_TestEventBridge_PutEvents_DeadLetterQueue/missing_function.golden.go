{
  "Source": "test.dlq.missing_function",
  "DetailType": "OrderCreated",
  "Detail": {
    "orderId": "o-1"
  },
  "MessageGroupID": "",
  "Attributes": {
    "ERROR_CODE": "String:NO_RESOURCE",
    "ERROR_MESSAGE": "String:Function not found: eb-dlq-no-such-function",
    "RETRY_ATTEMPTS": "Number:0",
    "RULE_ARN": "String:arn:aws:events:us-east-1:000000000000:rule/eb-dlq-missing-function-bus/eb-dlq-missing-function-rule"
  }
}