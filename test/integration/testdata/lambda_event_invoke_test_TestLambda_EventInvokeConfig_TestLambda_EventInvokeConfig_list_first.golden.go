{
  "FunctionEventInvokeConfigs": [
    {
      "DestinationConfig": {
        "OnFailure": {
          "Destination": "arn:aws:sqs:us-east-1:000000000000:failed"
        },
        "OnSuccess": {
          "Destination": "arn:aws:sns:us-east-1:000000000000:done"
        }
      },
      "FunctionArn": "arn:aws:lambda:us-east-1:000000000000:function:test-event-invoke-config:$LATEST",
      "LastModified": "2026-12-28T21:36:47.708Z",
      "MaximumEventAgeInSeconds": 60,
      "MaximumRetryAttempts": 0
    }
  ],
  "NextMarker": "arn:aws:lambda:us-east-1:000000000000:function:test-event-invoke-config:$LATEST",
  "ResultMetadata": {}
}