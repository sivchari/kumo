{
  "Attributes": {
    "Policy": "{\"Version\":\"2012-10-17\",\"Id\":\"mine\",\"Statement\":[{\"Action\":\"sqs:SendMessage\",\"Condition\":{\"ArnEquals\":{\"aws:SourceArn\":\"arn:aws:sns:us-east-1:000000000000:topic\"}},\"Effect\":\"Allow\",\"Principal\":{\"Service\":\"sns.amazonaws.com\"},\"Resource\":\"*\",\"Sid\":\"Existing\"}]}"
  },
  "ResultMetadata": {}
}