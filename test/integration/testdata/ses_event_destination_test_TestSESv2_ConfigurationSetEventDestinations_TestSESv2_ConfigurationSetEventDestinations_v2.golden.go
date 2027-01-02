{
  "EventDestinations": [
    {
      "MatchingEventTypes": [
        "BOUNCE"
      ],
      "Name": "topic",
      "CloudWatchDestination": null,
      "Enabled": false,
      "EventBridgeDestination": {
        "EventBusArn": "arn:aws:events:us-east-1:000000000000:event-bus/default"
      },
      "KinesisFirehoseDestination": null,
      "PinpointDestination": null,
      "SnsDestination": null
    }
  ],
  "ResultMetadata": {}
}