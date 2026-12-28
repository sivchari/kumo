{
  "ActionAfterCompletion": "NONE",
  "Arn": "arn:aws:scheduler:us-east-1:000000000000:schedule/test-read-back-group/Test_schedule.read-back",
  "CreationDate": "2026-12-28T23:55:55Z",
  "Description": null,
  "EndDate": null,
  "FlexibleTimeWindow": {
    "Mode": "OFF",
    "MaximumWindowInMinutes": null
  },
  "GroupName": "test-read-back-group",
  "KmsKeyArn": null,
  "LastModificationDate": "2026-12-28T23:55:55Z",
  "Name": "Test_schedule.read-back",
  "ScheduleExpression": "rate(2 hours)",
  "ScheduleExpressionTimezone": "UTC",
  "StartDate": null,
  "State": "ENABLED",
  "Target": {
    "Arn": "arn:aws:sqs:us-east-1:123456789012:other-queue",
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