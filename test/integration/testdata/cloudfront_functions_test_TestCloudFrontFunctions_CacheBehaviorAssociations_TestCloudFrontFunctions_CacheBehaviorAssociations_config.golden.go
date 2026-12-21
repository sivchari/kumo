{
  "DistributionConfig": {
    "CallerReference": "test-cf-function-associations-dnqi8h2625l3",
    "Comment": "function associations",
    "DefaultCacheBehavior": {
      "TargetOriginId": "assets",
      "ViewerProtocolPolicy": "redirect-to-https",
      "AllowedMethods": {
        "Items": [
          "GET",
          "HEAD"
        ],
        "Quantity": 2,
        "CachedMethods": {
          "Items": [
            "GET",
            "HEAD"
          ],
          "Quantity": 2
        }
      },
      "CachePolicyId": "4135ea2d-6df8-44a3-9df3-4b5a84be39ad",
      "Compress": null,
      "DefaultTTL": null,
      "FieldLevelEncryptionId": null,
      "ForwardedValues": null,
      "FunctionAssociations": {
        "Quantity": 1,
        "Items": [
          {
            "EventType": "viewer-request",
            "FunctionARN": "arn:aws:cloudfront::000000000000:function/kumo-assoc-request-fn"
          }
        ]
      },
      "GrpcConfig": null,
      "LambdaFunctionAssociations": {
        "Quantity": 0,
        "Items": null
      },
      "MaxTTL": null,
      "MinTTL": null,
      "OriginRequestPolicyId": null,
      "RealtimeLogConfigArn": null,
      "ResponseHeadersPolicyId": null,
      "SmoothStreaming": null,
      "TrustedKeyGroups": {
        "Enabled": false,
        "Quantity": 0,
        "Items": []
      },
      "TrustedSigners": {
        "Enabled": false,
        "Quantity": 0,
        "Items": []
      }
    },
    "Enabled": true,
    "Origins": {
      "Items": [
        {
          "DomainName": "assets.example.com",
          "Id": "assets",
          "ConnectionAttempts": null,
          "ConnectionTimeout": null,
          "CustomHeaders": null,
          "CustomOriginConfig": {
            "HTTPPort": 80,
            "HTTPSPort": 443,
            "OriginProtocolPolicy": "https-only",
            "IpAddressType": "",
            "OriginKeepaliveTimeout": null,
            "OriginMtlsConfig": null,
            "OriginReadTimeout": null,
            "OriginSslProtocols": null
          },
          "OriginAccessControlId": null,
          "OriginPath": null,
          "OriginShield": null,
          "ResponseCompletionTimeout": null,
          "S3OriginConfig": null,
          "VpcOriginConfig": null
        }
      ],
      "Quantity": 1
    },
    "Aliases": null,
    "AnycastIpListId": null,
    "CacheBehaviors": {
      "Quantity": 1,
      "Items": [
        {
          "PathPattern": "/api/*",
          "TargetOriginId": "assets",
          "ViewerProtocolPolicy": "redirect-to-https",
          "AllowedMethods": {
            "Items": [
              "GET",
              "HEAD",
              "OPTIONS"
            ],
            "Quantity": 3,
            "CachedMethods": {
              "Items": [
                "GET",
                "HEAD"
              ],
              "Quantity": 2
            }
          },
          "CachePolicyId": "4135ea2d-6df8-44a3-9df3-4b5a84be39ad",
          "Compress": true,
          "DefaultTTL": null,
          "FieldLevelEncryptionId": null,
          "ForwardedValues": null,
          "FunctionAssociations": {
            "Quantity": 1,
            "Items": [
              {
                "EventType": "viewer-response",
                "FunctionARN": "arn:aws:cloudfront::000000000000:function/kumo-assoc-response-fn"
              }
            ]
          },
          "GrpcConfig": null,
          "LambdaFunctionAssociations": {
            "Quantity": 0,
            "Items": null
          },
          "MaxTTL": null,
          "MinTTL": null,
          "OriginRequestPolicyId": "b689b0a8-53d0-40ab-baf2-68738e2966ac",
          "RealtimeLogConfigArn": null,
          "ResponseHeadersPolicyId": "67f7725c-6f97-4210-82d7-5512b31e9d03",
          "SmoothStreaming": null,
          "TrustedKeyGroups": {
            "Enabled": false,
            "Quantity": 0,
            "Items": []
          },
          "TrustedSigners": {
            "Enabled": false,
            "Quantity": 0,
            "Items": []
          }
        }
      ]
    },
    "ConnectionFunctionAssociation": null,
    "ConnectionMode": "",
    "ContinuousDeploymentPolicyId": null,
    "CustomErrorResponses": {
      "Quantity": 0,
      "Items": null
    },
    "DefaultRootObject": null,
    "HttpVersion": "http2",
    "IsIPV6Enabled": null,
    "Logging": {
      "Bucket": "",
      "Enabled": false,
      "IncludeCookies": false,
      "Prefix": ""
    },
    "OriginGroups": {
      "Quantity": 0,
      "Items": null
    },
    "PriceClass": "PriceClass_All",
    "Restrictions": null,
    "Staging": null,
    "TenantConfig": null,
    "ViewerCertificate": {
      "ACMCertificateArn": null,
      "Certificate": null,
      "CertificateSource": "",
      "CloudFrontDefaultCertificate": true,
      "IAMCertificateId": null,
      "MinimumProtocolVersion": "TLSv1",
      "SSLSupportMethod": ""
    },
    "ViewerMtlsConfig": null,
    "WebACLId": null
  },
  "ETag": "E4a97fd36-e6a0-49e9-9f8a-db03e7db",
  "ResultMetadata": {}
}