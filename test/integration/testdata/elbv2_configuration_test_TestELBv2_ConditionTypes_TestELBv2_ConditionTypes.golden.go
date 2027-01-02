{
  "1": [
    {
      "Field": "http-header",
      "HttpHeaderConfig": {
        "HttpHeaderName": "X-Environment",
        "Values": [
          "blue",
          "123"
        ]
      },
      "Values": [
        "blue",
        "123"
      ]
    },
    {
      "Field": "query-string",
      "QueryStringConfig": {
        "Values": [
          {
            "Key": "version",
            "Value": "2"
          },
          {
            "Value": "true"
          }
        ]
      },
      "Values": []
    }
  ],
  "2": [
    {
      "Field": "host-header",
      "HostHeaderConfig": {
        "RegexValues": [
          "^api[0-9]+\\.example\\.com$"
        ],
        "Values": []
      },
      "Values": []
    },
    {
      "Field": "path-pattern",
      "PathPatternConfig": {
        "Values": [
          "/legacy"
        ]
      },
      "Values": [
        "/legacy"
      ]
    }
  ],
  "3": [
    {
      "Field": "http-request-method",
      "HttpRequestMethodConfig": {
        "Values": [
          "PUT"
        ]
      },
      "Values": [
        "PUT"
      ]
    },
    {
      "Field": "source-ip",
      "SourceIpConfig": {
        "Values": [
          "10.0.0.0/8"
        ]
      },
      "Values": [
        "10.0.0.0/8"
      ]
    }
  ],
  "default": []
}