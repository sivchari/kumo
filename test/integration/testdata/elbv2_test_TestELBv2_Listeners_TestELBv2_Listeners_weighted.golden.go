[
  {
    "AlpnPolicy": null,
    "Certificates": null,
    "DefaultActions": [
      {
        "AuthenticateCognitoConfig": null,
        "AuthenticateOidcConfig": null,
        "FixedResponseConfig": null,
        "ForwardConfig": {
          "TargetGroupStickinessConfig": {
            "DurationSeconds": 600,
            "Enabled": true
          },
          "TargetGroups": [
            {
              "TargetGroupArn": "blue",
              "Weight": 1000
            },
            {
              "TargetGroupArn": "green",
              "Weight": 0
            }
          ]
        },
        "JwtValidationConfig": null,
        "Order": 5,
        "RedirectConfig": null,
        "TargetGroupArn": null,
        "Type": "forward"
      }
    ],
    "ListenerArn": "port80",
    "LoadBalancerArn": "app",
    "MutualAuthentication": null,
    "Port": 80,
    "Protocol": "HTTP",
    "SslPolicy": null
  }
]