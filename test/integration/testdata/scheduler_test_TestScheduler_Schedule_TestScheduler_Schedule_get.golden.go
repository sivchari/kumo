{
  "ActionAfterCompletion": "DELETE",
  "Arn": "arn:aws:scheduler:us-east-1:000000000000:schedule/test-read-back-group/Test_schedule.read-back",
  "CreationDate": "2026-12-28T23:55:55Z",
  "Description": "orders",
  "EndDate": null,
  "FlexibleTimeWindow": {
    "Mode": "FLEXIBLE",
    "MaximumWindowInMinutes": 15
  },
  "GroupName": "test-read-back-group",
  "KmsKeyArn": "arn:aws:kms:us-east-1:123456789012:key/orders",
  "LastModificationDate": "2026-12-28T23:55:55Z",
  "Name": "Test_schedule.read-back",
  "ScheduleExpression": "rate(1 hour)",
  "ScheduleExpressionTimezone": "Asia/Tokyo",
  "StartDate": null,
  "State": "DISABLED",
  "Target": {
    "Arn": "arn:aws:sqs:us-east-1:123456789012:my-queue",
    "RoleArn": "arn:aws:iam::123456789012:role/scheduler-role",
    "DeadLetterConfig": null,
    "EcsParameters": null,
    "EventBridgeParameters": null,
    "Input": null,
    "KinesisParameters": null,
    "RetryPolicy": null,
    "SageMakerPipelineParameters": null,
    "SqsParameters": null
  },
  "ResultMetadata": {}
}