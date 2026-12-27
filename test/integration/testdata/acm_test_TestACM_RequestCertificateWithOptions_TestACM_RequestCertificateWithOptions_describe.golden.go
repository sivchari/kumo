{
  "Certificate": {
    "CertificateArn": "arn:aws:acm:us-east-1:000000000000:certificate/17106d9f-c437-4a6c-befe-193d0b61c8fb",
    "CertificateAuthorityArn": null,
    "CreatedAt": "2026-03-23T07:45:24.814Z",
    "DomainName": "options-test.example.com",
    "DomainValidationOptions": [
      {
        "DomainName": "options-test.example.com",
        "HttpRedirect": null,
        "ResourceRecord": {
          "Name": "_fdc0993c0af2610b1aeb01d0163b89bc.options-test.example.com.",
          "Type": "CNAME",
          "Value": "_4d7bcd744612c89633122abd1c3ea615.svbnowoeuu.acm-validations.aws."
        },
        "ValidationDomain": "options-test.example.com",
        "ValidationEmails": null,
        "ValidationMethod": "DNS",
        "ValidationStatus": "SUCCESS"
      }
    ],
    "ExtendedKeyUsages": [
      {
        "Name": "TLS_WEB_SERVER_AUTHENTICATION",
        "OID": "1.3.6.1.5.5.7.3.1"
      }
    ],
    "FailureReason": "",
    "ImportedAt": null,
    "InUseBy": null,
    "IssuedAt": "2026-03-23T07:45:24.814Z",
    "Issuer": "kumo local CA",
    "KeyAlgorithm": "EC_prime256v1",
    "KeyUsages": [
      {
        "Name": "DIGITAL_SIGNATURE"
      }
    ],
    "ManagedBy": "",
    "NotAfter": "2027-03-23T07:45:24Z",
    "NotBefore": "2026-03-23T07:45:24Z",
    "Options": {
      "CertificateTransparencyLoggingPreference": "ENABLED",
      "Export": ""
    },
    "RenewalEligibility": "INELIGIBLE",
    "RenewalSummary": null,
    "RevocationReason": "",
    "RevokedAt": null,
    "Serial": "d4f59677b399c61fa428759b27299d6b",
    "SignatureAlgorithm": "SHA256WITHECDSA",
    "Status": "ISSUED",
    "Subject": "CN=options-test.example.com",
    "SubjectAlternativeNames": null,
    "Type": "AMAZON_ISSUED"
  },
  "ResultMetadata": {}
}