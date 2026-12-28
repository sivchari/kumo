{
  "NextToken": null,
  "Targets": [
    {
      "Arn": "arn:aws:sqs:us-east-1:000000000000:eb-targets.fifo",
      "Id": "all",
      "AppSyncParameters": null,
      "BatchParameters": null,
      "DeadLetterConfig": {
        "Arn": "arn:aws:sqs:us-east-1:000000000000:eb-targets-dlq"
      },
      "EcsParameters": null,
      "HttpParameters": {
        "HeaderParameters": {
          "x-header": "h"
        },
        "PathParameterValues": [
          "first"
        ],
        "QueryStringParameters": {
          "q": "v"
        }
      },
      "Input": null,
      "InputPath": "$.detail",
      "InputTransformer": null,
      "KinesisParameters": null,
      "RedshiftDataParameters": null,
      "RetryPolicy": {
        "MaximumEventAgeInSeconds": 60,
        "MaximumRetryAttempts": 0
      },
      "RoleArn": "arn:aws:iam::000000000000:role/events",
      "RunCommandParameters": null,
      "SageMakerPipelineParameters": null,
      "SqsParameters": {
        "MessageGroupId": "orders"
      }
    },
    {
      "Arn": "arn:aws:lambda:us-east-1:000000000000:function:eb-targets",
      "Id": "input",
      "AppSyncParameters": null,
      "BatchParameters": null,
      "DeadLetterConfig": null,
      "EcsParameters": null,
      "HttpParameters": null,
      "Input": "{\"a\":1}",
      "InputPath": null,
      "InputTransformer": null,
      "KinesisParameters": null,
      "RedshiftDataParameters": null,
      "RetryPolicy": null,
      "RoleArn": null,
      "RunCommandParameters": null,
      "SageMakerPipelineParameters": null,
      "SqsParameters": null
    },
    {
      "Arn": "arn:aws:sns:us-east-1:000000000000:eb-targets",
      "Id": "transformer",
      "AppSyncParameters": null,
      "BatchParameters": null,
      "DeadLetterConfig": null,
      "EcsParameters": null,
      "HttpParameters": null,
      "Input": null,
      "InputPath": null,
      "InputTransformer": {
        "InputTemplate": "{\"id\": \u003cid\u003e}",
        "InputPathsMap": {
          "id": "$.detail.id"
        }
      },
      "KinesisParameters": null,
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