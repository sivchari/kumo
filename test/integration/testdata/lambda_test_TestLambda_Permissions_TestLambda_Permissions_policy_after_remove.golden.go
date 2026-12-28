{
  "Policy": "{\"Version\":\"2012-10-17\",\"Id\":\"test-function-permissions-policy\",\"Statement\":[{\"Sid\":\"public-url\",\"Effect\":\"Allow\",\"Principal\":{\"Service\":\"*\"},\"Action\":\"lambda:InvokeFunctionUrl\",\"Resource\":\"arn:aws:lambda:us-east-1:000000000000:function:test-function-permissions\",\"Condition\":{\"StringEquals\":{\"lambda:FunctionUrlAuthType\":\"NONE\"}}}]}",
  "RevisionId": "6ec5fbc3-687a-49dd-9de2-d19efe729b9f",
  "ResultMetadata": {}
}