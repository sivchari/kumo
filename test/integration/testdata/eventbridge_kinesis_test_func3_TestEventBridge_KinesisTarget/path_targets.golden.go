{
  "NextToken": null,
  "Targets": [
    {
      "Arn": "arn:aws:kinesis:us-east-1:000000000000:stream/test-events-kinesis-path",
      "Id": "stream",
      "AppSyncParameters": null,
      "BatchParameters": null,
      "DeadLetterConfig": null,
      "EcsParameters": null,
      "HttpParameters": null,
      "Input": null,
      "InputPath": null,
      "InputTransformer": null,
      "KinesisParameters": {
        "PartitionKeyPath": "$.detail.order"
      },
      "RedshiftDataParameters": null,
      "RetryPolicy": null,
      "RoleArn": null,
      "RunCommandParameters": null,
      "SageMakerPipelineParameters": null,
      "SqsParameters": null
    }
  ],
  "ResultMetadata": {}
}