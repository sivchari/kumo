{
  "ArchivingOptions": {
    "ArchiveArn": "arn:aws:ses:us-east-1:000000000000:mailmanager-archive/a"
  },
  "ConfigurationSetName": "sesv2-all-options",
  "DeliveryOptions": {
    "MaxDeliverySeconds": 600,
    "SendingPoolName": "pool",
    "TlsPolicy": "REQUIRE"
  },
  "ReputationOptions": {
    "LastFreshStart": "2026-01-02T03:04:05Z",
    "ReputationMetricsEnabled": true
  },
  "SendingOptions": {
    "SendingEnabled": true
  },
  "SuppressionOptions": {
    "SuppressedReasons": [
      "BOUNCE"
    ],
    "ValidationOptions": null
  },
  "Tags": null,
  "TrackingOptions": {
    "CustomRedirectDomain": "links.example.com",
    "HttpsPolicy": "REQUIRE"
  },
  "VdmOptions": {
    "DashboardOptions": {
      "EngagementMetrics": "ENABLED"
    },
    "GuardianOptions": null
  },
  "ResultMetadata": {}
}