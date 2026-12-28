{
  "AmazonManagedKafkaEventSourceConfig": null,
  "BatchSize": 100,
  "BisectBatchOnFunctionError": true,
  "DestinationConfig": {
    "OnFailure": {
      "Destination": "arn:aws:sqs:us-east-1:000000000000:test-esm-dlq"
    },
    "OnSuccess": null
  },
  "DocumentDBEventSourceConfig": null,
  "EventSourceArn": "arn:aws:kinesis:us-east-1:000000000000:stream/test-esm-settings",
  "EventSourceMappingArn": "arn:aws:lambda:us-east-1:000000000000:event-source-mapping:f368dd90-69cc-48f5-8001-69ccf368dd90",
  "FilterCriteria": {
    "Filters": [
      {
        "Pattern": "{\"data\":{\"a\":[1]}}"
      }
    ]
  },
  "FilterCriteriaError": null,
  "FunctionArn": "arn:aws:lambda:us-east-1:000000000000:function:test-esm-stream-settings",
  "FunctionResponseTypes": [
    "ReportBatchItemFailures"
  ],
  "KMSKeyArn": null,
  "LastModified": "2026-12-28T12:12:35.182Z",
  "LastProcessingResult": "No records processed",
  "LoggingConfig": null,
  "MaximumBatchingWindowInSeconds": null,
  "MaximumRecordAgeInSeconds": 3600,
  "MaximumRetryAttempts": 3,
  "MetricsConfig": null,
  "ParallelizationFactor": 2,
  "ProvisionedPollerConfig": null,
  "Queues": null,
  "ScalingConfig": null,
  "SelfManagedEventSource": null,
  "SelfManagedKafkaEventSourceConfig": null,
  "SourceAccessConfigurations": null,
  "StartingPosition": "TRIM_HORIZON",
  "StartingPositionTimestamp": null,
  "State": "Enabled",
  "StateTransitionReason": null,
  "Topics": null,
  "TumblingWindowInSeconds": 30,
  "UUID": "f368dd90-69cc-48f5-8001-69ccf368dd90",
  "ResultMetadata": {}
}