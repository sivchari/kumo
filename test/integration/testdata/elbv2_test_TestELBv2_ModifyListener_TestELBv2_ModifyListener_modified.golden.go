{
  "port53": [
    {
      "AlpnPolicy": null,
      "Certificates": null,
      "DefaultActions": [
        {
          "AuthenticateCognitoConfig": null,
          "AuthenticateOidcConfig": null,
          "FixedResponseConfig": null,
          "ForwardConfig": null,
          "JwtValidationConfig": null,
          "Order": null,
          "RedirectConfig": null,
          "TargetGroupArn": "green",
          "Type": "forward"
        }
      ],
      "ListenerArn": "port53",
      "LoadBalancerArn": "net",
      "MutualAuthentication": null,
      "Port": 53,
      "Protocol": "UDP",
      "SslPolicy": null
    }
  ],
  "port80": [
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
      "Port": 8080,
      "Protocol": "HTTP",
      "SslPolicy": null
    }
  ],
  "port81": [
    {
      "AlpnPolicy": null,
      "Certificates": null,
      "DefaultActions": [
        {
          "AuthenticateCognitoConfig": null,
          "AuthenticateOidcConfig": null,
          "FixedResponseConfig": null,
          "ForwardConfig": null,
          "JwtValidationConfig": null,
          "Order": null,
          "RedirectConfig": null,
          "TargetGroupArn": "green",
          "Type": "forward"
        }
      ],
      "ListenerArn": "port81",
      "LoadBalancerArn": "app",
      "MutualAuthentication": null,
      "Port": 81,
      "Protocol": "HTTP",
      "SslPolicy": null
    }
  ]
}