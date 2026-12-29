{
  "EventBridgeConfiguration": {},
  "LambdaFunctionConfigurations": null,
  "QueueConfigurations": [
    {
      "Events": [
        "s3:ObjectCreated:*"
      ],
      "QueueArn": "arn:aws:sqs:us-east-1:000000000000:test-cli-s3api-config",
      "Filter": {
        "Key": {
          "FilterRules": [
            {
              "Name": "prefix",
              "Value": "uploads/"
            }
          ]
        }
      },
      "Id": "uploads"
    }
  ],
  "TopicConfigurations": null,
  "ResultMetadata": {}
}