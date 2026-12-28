{
  "CachePolicy": {
    "CachePolicyConfig": {
      "MinTTL": 0,
      "Name": "test-cf-cache-policy-lifecycle-3131081842689696142",
      "Comment": "updated",
      "DefaultTTL": 40000000,
      "MaxTTL": 40000000,
      "ParametersInCacheKeyAndForwardedToOrigin": {
        "CookiesConfig": {
          "CookieBehavior": "none",
          "Cookies": null
        },
        "EnableAcceptEncodingGzip": true,
        "HeadersConfig": {
          "HeaderBehavior": "whitelist",
          "Headers": {
            "Quantity": 1,
            "Items": [
              "Host"
            ]
          }
        },
        "QueryStringsConfig": {
          "QueryStringBehavior": "whitelist",
          "QueryStrings": {
            "Quantity": 1,
            "Items": [
              "v"
            ]
          }
        },
        "EnableAcceptEncodingBrotli": null
      }
    },
    "Id": "fdde50c0-f660-4696-b3b0-90c285d13e5a",
    "LastModifiedTime": "2026-12-28T21:29:20Z"
  },
  "ETag": "E1084161f-f32f-4a18-b258-ea38e3e2",
  "ResultMetadata": {}
}