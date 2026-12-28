{
  "DestinationConfig": {
    "OnFailure": {
      "Destination": "arn:aws:sqs:us-east-1:000000000000:failed"
    },
    "OnSuccess": {
      "Destination": null
    }
  },
  "FunctionArn": "arn:aws:lambda:us-east-1:000000000000:function:test-event-invoke-config:$LATEST",
  "LastModified": "2026-12-28T21:36:47.701Z",
  "MaximumEventAgeInSeconds": 60,
  "MaximumRetryAttempts": 0,
  "ResultMetadata": {}
}