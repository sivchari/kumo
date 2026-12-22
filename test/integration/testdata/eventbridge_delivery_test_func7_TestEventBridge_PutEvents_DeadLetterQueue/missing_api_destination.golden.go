{
  "Source": "test.dlq.missing_api_destination",
  "DetailType": "OrderCreated",
  "Detail": {
    "orderId": "o-1"
  },
  "MessageGroupID": "",
  "Attributes": {
    "ERROR_CODE": "String:NO_RESOURCE",
    "ERROR_MESSAGE": "String:API destination does not exist: arn:aws:events:us-east-1:000000000000:api-destination/eb-dlq-no-such-destination",
    "RETRY_ATTEMPTS": "Number:0",
    "RULE_ARN": "String:arn:aws:events:us-east-1:000000000000:rule/eb-dlq-missing-api-destination-bus/eb-dlq-missing-api-destination-rule"
  }
}