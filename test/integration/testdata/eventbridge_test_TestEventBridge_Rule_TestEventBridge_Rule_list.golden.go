{
  "NextToken": null,
  "Rules": [
    {
      "Arn": "arn:aws:events:us-east-1:000000000000:rule/eb-read-back-rule",
      "Description": "orders",
      "EventBusName": "default",
      "EventPattern": "{\"source\":[\"eb.rule\"]}",
      "ManagedBy": null,
      "Name": "eb-read-back-rule",
      "RoleArn": "arn:aws:iam::000000000000:role/events",
      "ScheduleExpression": "rate(5 minutes)",
      "State": "DISABLED"
    }
  ],
  "ResultMetadata": {}
}