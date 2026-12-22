{
  "Source": "test.dlq.deleted_topic",
  "DetailType": "OrderCreated",
  "Detail": {
    "orderId": "o-1"
  },
  "MessageGroupID": "",
  "Attributes": {
    "ERROR_CODE": "String:NO_RESOURCE",
    "ERROR_MESSAGE": "String:Topic does not exist: arn:aws:sns:us-east-1:000000000000:eb-dlq-deleted-topic",
    "RETRY_ATTEMPTS": "Number:0",
    "RULE_ARN": "String:arn:aws:events:us-east-1:000000000000:rule/eb-dlq-deleted-topic-bus/eb-dlq-deleted-topic-rule"
  }
}