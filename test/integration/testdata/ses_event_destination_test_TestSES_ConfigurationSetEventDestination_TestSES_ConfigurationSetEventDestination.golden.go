{
  "ConfigurationSet": {
    "Name": "ses-v1-destinations"
  },
  "DeliveryOptions": null,
  "EventDestinations": [
    {
      "MatchingEventTypes": [
        "send",
        "renderingFailure"
      ],
      "Name": "metrics",
      "CloudWatchDestination": {
        "DimensionConfigurations": [
          {
            "DefaultDimensionValue": "none",
            "DimensionName": "kind",
            "DimensionValueSource": "messageTag"
          }
        ]
      },
      "Enabled": true,
      "KinesisFirehoseDestination": null,
      "SNSDestination": null
    }
  ],
  "ReputationOptions": {
    "LastFreshStart": null,
    "ReputationMetricsEnabled": false,
    "SendingEnabled": true
  },
  "TrackingOptions": null,
  "ResultMetadata": {}
}