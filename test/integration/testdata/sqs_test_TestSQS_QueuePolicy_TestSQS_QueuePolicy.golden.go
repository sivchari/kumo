{
  "Attributes": {
    "ApproximateNumberOfMessages": "0",
    "ApproximateNumberOfMessagesDelayed": "0",
    "ApproximateNumberOfMessagesNotVisible": "0",
    "CreatedTimestamp": "1797760747",
    "DelaySeconds": "0",
    "LastModifiedTimestamp": "1797760747",
    "MaximumMessageSize": "1048576",
    "MessageRetentionPeriod": "345600",
    "Policy": "{\"Version\":\"2012-10-17\",\"Statement\":[{\"Sid\":\"AllowSNS\",\"Effect\":\"Allow\",\"Principal\":{\"Service\":\"sns.amazonaws.com\"},\"Action\":\"sqs:SendMessage\",\"Resource\":\"*\"}]}",
    "QueueArn": "arn:aws:sqs:us-east-1:000000000000:test-queue-policy",
    "ReceiveMessageWaitTimeSeconds": "0",
    "SqsManagedSseEnabled": "true",
    "VisibilityTimeout": "30"
  },
  "ResultMetadata": {}
}