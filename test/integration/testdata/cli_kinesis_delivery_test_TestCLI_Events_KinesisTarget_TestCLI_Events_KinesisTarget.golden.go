{
  "NextToken": null,
  "ResultMetadata": {},
  "Targets": [
    {
      "AppSyncParameters": null,
      "Arn": "arn:aws:kinesis:us-east-1:000000000000:stream/test-cli-events-kinesis",
      "BatchParameters": null,
      "DeadLetterConfig": null,
      "EcsParameters": null,
      "HttpParameters": null,
      "Id": "stream",
      "Input": null,
      "InputPath": null,
      "InputTransformer": null,
      "KinesisParameters": {
        "PartitionKeyPath": "$.detail.id"
      },
      "RedshiftDataParameters": null,
      "RetryPolicy": null,
      "RoleArn": null,
      "RunCommandParameters": null,
      "SageMakerPipelineParameters": null,
      "SqsParameters": null
    }
  ]
}