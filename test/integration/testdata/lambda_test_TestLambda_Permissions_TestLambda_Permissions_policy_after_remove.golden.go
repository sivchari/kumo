{
  "Policy": "{\"Version\":\"2012-10-17\",\"Id\":\"test-function-permissions-policy\",\"Statement\":[{\"Sid\":\"public-url\",\"Effect\":\"Allow\",\"Principal\":\"*\",\"Action\":\"lambda:InvokeFunctionUrl\",\"Resource\":\"arn:aws:lambda:us-east-1:000000000000:function:test-function-permissions\",\"Condition\":{\"StringEquals\":{\"lambda:FunctionUrlAuthType\":\"NONE\"}}}]}",
  "RevisionId": "d294777b-2780-4bd4-8f84-955a7e38db80",
  "ResultMetadata": {}
}