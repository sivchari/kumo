{
  "Statement": "{\"Sid\":\"from-bucket\",\"Effect\":\"Allow\",\"Principal\":{\"Service\":\"s3.amazonaws.com\"},\"Action\":\"lambda:InvokeFunction\",\"Resource\":\"arn:aws:lambda:us-east-1:000000000000:function:test-function-permissions\",\"Condition\":{\"ArnLike\":{\"AWS:SourceArn\":\"arn:aws:s3:::source-bucket\"},\"StringEquals\":{\"AWS:SourceAccount\":\"000000000000\"}}}",
  "ResultMetadata": {}
}