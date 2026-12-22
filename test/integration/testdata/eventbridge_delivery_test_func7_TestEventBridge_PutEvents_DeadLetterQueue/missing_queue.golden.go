{
  "Source": "test.dlq.missing_queue",
  "DetailType": "OrderCreated",
  "Detail": {
    "orderId": "o-1"
  },
  "MessageGroupID": "",
  "Attributes": {
    "ERROR_CODE": "String:NO_RESOURCE",
    "ERROR_MESSAGE": "String:The specified queue does not exist",
    "RETRY_ATTEMPTS": "Number:0",
    "RULE_ARN": "String:arn:aws:events:us-east-1:000000000000:rule/eb-dlq-missing-queue-bus/eb-dlq-missing-queue-rule"
  }
}