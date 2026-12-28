{
  "ARN": null,
  "DistributionConfig": {
    "CallerReference": "REF",
    "Comment": "lifecycle",
    "DefaultCacheBehavior": {
      "TargetOriginId": "web",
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
            "HEAD",
            "OPTIONS"
          ],
          "Quantity": 3
        }
      },
      "CachePolicyId": "4135ea2d-6df8-44a3-9df3-4b5a84be39ad",
      "Compress": true,
      "DefaultTTL": null,
      "FieldLevelEncryptionId": "lifecycle-fle",
      "ForwardedValues": null,
      "FunctionAssociations": {
        "Quantity": 0,
        "Items": null
      },
      "GrpcConfig": null,
      "LambdaFunctionAssociations": {
        "Quantity": 0,
        "Items": null
      },
      "MaxTTL": null,
      "MinTTL": null,
      "OriginRequestPolicyId": null,
      "RealtimeLogConfigArn": "arn:aws:cloudfront::000000000000:realtime-log-config/lifecycle",
      "ResponseHeadersPolicyId": null,
      "SmoothStreaming": true,
      "TrustedKeyGroups": {
        "Enabled": true,
        "Quantity": 1,
        "Items": [
          "KEY_GROUP"
        ]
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
          "DomainName": "web.example.com",
          "Id": "web",
          "ConnectionAttempts": 2,
          "ConnectionTimeout": 7,
          "CustomHeaders": null,
          "CustomOriginConfig": {
            "HTTPPort": 8080,
            "HTTPSPort": 8443,
            "OriginProtocolPolicy": "https-only",
            "IpAddressType": "",
            "OriginKeepaliveTimeout": 10,
            "OriginMtlsConfig": null,
            "OriginReadTimeout": 45,
            "OriginSslProtocols": {
              "Items": [
                "TLSv1.2"
              ],
              "Quantity": 1
            }
          },
          "OriginAccessControlId": null,
          "OriginPath": "/v1",
          "OriginShield": null,
          "ResponseCompletionTimeout": null,
          "S3OriginConfig": null,
          "VpcOriginConfig": null
        },
        {
          "DomainName": "assets.s3.us-east-1.amazonaws.com",
          "Id": "assets",
          "ConnectionAttempts": null,
          "ConnectionTimeout": null,
          "CustomHeaders": null,
          "CustomOriginConfig": null,
          "OriginAccessControlId": "OAC",
          "OriginPath": null,
          "OriginShield": null,
          "ResponseCompletionTimeout": null,
          "S3OriginConfig": {
            "OriginAccessIdentity": "",
            "OriginReadTimeout": null
          },
          "VpcOriginConfig": null
        }
      ],
      "Quantity": 2
    },
    "Aliases": {
      "Quantity": 1,
      "Items": [
        "www.example.com"
      ]
    },
    "AnycastIpListId": null,
    "CacheBehaviors": {
      "Quantity": 0,
      "Items": []
    },
    "ConnectionFunctionAssociation": null,
    "ConnectionMode": "",
    "ContinuousDeploymentPolicyId": null,
    "CustomErrorResponses": {
      "Quantity": 2,
      "Items": [
        {
          "ErrorCode": 404,
          "ErrorCachingMinTTL": 30,
          "ResponseCode": "404",
          "ResponsePagePath": "/errors/404.html"
        },
        {
          "ErrorCode": 503,
          "ErrorCachingMinTTL": 5,
          "ResponseCode": null,
          "ResponsePagePath": null
        }
      ]
    },
    "DefaultRootObject": "index.html",
    "HttpVersion": "http2and3",
    "IsIPV6Enabled": true,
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
      "ACMCertificateArn": "arn:aws:acm:us-east-1:000000000000:certificate/lifecycle",
      "Certificate": null,
      "CertificateSource": "",
      "CloudFrontDefaultCertificate": null,
      "IAMCertificateId": null,
      "MinimumProtocolVersion": "TLSv1.2_2021",
      "SSLSupportMethod": "sni-only"
    },
    "ViewerMtlsConfig": null,
    "WebACLId": null
  },
  "DomainName": null,
  "Id": null,
  "InProgressInvalidationBatches": null,
  "LastModifiedTime": null,
  "Status": "Deployed",
  "ActiveTrustedKeyGroups": null,
  "ActiveTrustedSigners": null,
  "AliasICPRecordals": null
}