{
  "Attributes": {
    "Policy": "{\"Version\":\"2012-10-17\",\"Id\":\"mine\",\"Statement\":[{\"Action\":\"sqs:SendMessage\",\"Effect\":\"Allow\",\"Principal\":\"*\",\"Resource\":\"*\",\"Sid\":\"Existing\"},{\"Action\":\"SQS:ReceiveMessage\",\"Effect\":\"Allow\",\"Principal\":{\"AWS\":\"arn:aws:iam::111111111111:root\"},\"Resource\":\"arn:aws:sqs:us-east-1:000000000000:test-queue-lone-statement\",\"Sid\":\"Added\"}]}"
  },
  "ResultMetadata": {}
}