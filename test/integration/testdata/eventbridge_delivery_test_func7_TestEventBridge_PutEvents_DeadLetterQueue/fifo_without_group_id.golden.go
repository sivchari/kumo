{
  "Source": "test.dlq.fifo_without_group_id",
  "DetailType": "OrderCreated",
  "Detail": {
    "orderId": "o-1"
  },
  "MessageGroupID": "",
  "Attributes": {
    "ERROR_CODE": "String:INVALID_PARAMETER",
    "ERROR_MESSAGE": "String:The request must contain the parameter MessageGroupId",
    "RETRY_ATTEMPTS": "Number:0",
    "RULE_ARN": "String:arn:aws:events:us-east-1:000000000000:rule/eb-dlq-fifo-without-group-id-bus/eb-dlq-fifo-without-group-id-rule"
  }
}