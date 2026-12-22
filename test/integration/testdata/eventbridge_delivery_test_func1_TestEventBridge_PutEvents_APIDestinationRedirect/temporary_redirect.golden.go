{
  "Source": "test.redirect.temporary_redirect",
  "DetailType": "OrderCreated",
  "Detail": {
    "orderId": "o-1"
  },
  "MessageGroupID": "",
  "Attributes": {
    "ERROR_CODE": "String:ERROR_FROM_TARGET",
    "ERROR_MESSAGE": "String:Temporary Redirect",
    "RETRY_ATTEMPTS": "Number:0",
    "RULE_ARN": "String:arn:aws:events:us-east-1:000000000000:rule/eb-redirect-temporary-redirect-bus/eb-redirect-temporary-redirect-rule",
    "TARGET_ARN": "String:arn:aws:events:us-east-1:000000000000:api-destination/eb-redirect-temporary-redirect"
  }
}