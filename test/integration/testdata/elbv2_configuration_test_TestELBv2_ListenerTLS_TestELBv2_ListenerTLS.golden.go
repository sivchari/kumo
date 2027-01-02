{
  "1 created": {
    "certificates": [
      {
        "CertificateArn": "arn:aws:acm:us-east-1:000000000000:certificate/first"
      }
    ],
    "mutual": {
      "AdvertiseTrustStoreCaNames": "",
      "Mode": "off",
      "TrustStoreAssociationStatus": ""
    },
    "protocol": "HTTPS",
    "sslPolicy": "ELBSecurityPolicy-2016-08"
  },
  "2 settings": {
    "certificates": [
      {
        "CertificateArn": "arn:aws:acm:us-east-1:000000000000:certificate/second"
      }
    ],
    "mutual": {
      "AdvertiseTrustStoreCaNames": "",
      "IgnoreClientCertificateExpiry": true,
      "Mode": "verify",
      "TrustStoreArn": "arn:aws:elasticloadbalancing:us-east-1:000000000000:truststore/clients/0123456789abcdef",
      "TrustStoreAssociationStatus": ""
    },
    "protocol": "HTTPS",
    "sslPolicy": "ELBSecurityPolicy-TLS13-1-2-2021-06"
  },
  "3 port only": {
    "certificates": [
      {
        "CertificateArn": "arn:aws:acm:us-east-1:000000000000:certificate/second"
      }
    ],
    "mutual": {
      "AdvertiseTrustStoreCaNames": "",
      "IgnoreClientCertificateExpiry": true,
      "Mode": "verify",
      "TrustStoreArn": "arn:aws:elasticloadbalancing:us-east-1:000000000000:truststore/clients/0123456789abcdef",
      "TrustStoreAssociationStatus": ""
    },
    "protocol": "HTTPS",
    "sslPolicy": "ELBSecurityPolicy-TLS13-1-2-2021-06"
  },
  "4 plain HTTP": {
    "protocol": "HTTP"
  },
  "5 TLS": {
    "alpnPolicy": [
      "HTTP2Preferred"
    ],
    "certificates": [
      {
        "CertificateArn": "arn:aws:acm:us-east-1:000000000000:certificate/third"
      }
    ],
    "protocol": "TLS",
    "sslPolicy": "ELBSecurityPolicy-2016-08"
  }
}