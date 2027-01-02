{
  "Listeners": [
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
          "TargetGroupArn": "arn:aws:elasticloadbalancing:us-east-1:000000000000:targetgroup/cli-elbv2/318c349b-bbed-483",
          "Type": "forward"
        }
      ],
      "ListenerArn": "arn:aws:elasticloadbalancing:us-east-1:000000000000:listener/app/cli-elbv2/8e081d5c-fb5f-43f/8ba0386c-9846-465",
      "LoadBalancerArn": "arn:aws:elasticloadbalancing:us-east-1:000000000000:loadbalancer/app/cli-elbv2/8e081d5c-fb5f-43f",
      "MutualAuthentication": null,
      "Port": 8000,
      "Protocol": "HTTP",
      "SslPolicy": null
    }
  ],
  "NextMarker": null,
  "ResultMetadata": {}
}