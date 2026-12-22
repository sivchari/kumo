{
  "NextToken": null,
  "Targets": [
    {
      "Arn": "arn:aws:sqs:us-east-1:000000000000:eb-target-settings.fifo",
      "Id": "target",
      "AppSyncParameters": null,
      "BatchParameters": null,
      "DeadLetterConfig": {
        "Arn": "arn:aws:sqs:us-east-1:000000000000:eb-target-settings-dlq"
      },
      "EcsParameters": null,
      "HttpParameters": null,
      "Input": null,
      "InputPath": null,
      "InputTransformer": null,
      "KinesisParameters": null,
      "RedshiftDataParameters": null,
      "RetryPolicy": {
        "MaximumEventAgeInSeconds": 60,
        "MaximumRetryAttempts": 0
      },
      "RoleArn": null,
      "RunCommandParameters": null,
      "SageMakerPipelineParameters": null,
      "SqsParameters": {
        "MessageGroupId": "orders"
      }
    }
  ],
  "ResultMetadata": {}
}