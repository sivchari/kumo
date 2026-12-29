{
  "Certificate": {
    "CertificateArn": "arn:aws:acm:us-east-1:000000000000:certificate/75a84988-284a-49ed-b91b-c86dd7ce4ae0",
    "CertificateAuthorityArn": null,
    "CreatedAt": "2026-08-06T07:46:54.137Z",
    "DomainName": "cli-test.example.com",
    "DomainValidationOptions": [
      {
        "DomainName": "cli-test.example.com",
        "HttpRedirect": null,
        "ResourceRecord": {
          "Name": "_edb4e9f2e5296cf28bfb9e1a6bef0ae4.cli-test.example.com.",
          "Type": "CNAME",
          "Value": "_f69fc50a1b01e83e9a145243b3e38819.uqqvptelbl.acm-validations.aws."
        },
        "ValidationDomain": "cli-test.example.com",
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
    "IssuedAt": "2026-08-06T07:46:54.137Z",
    "Issuer": "kumo local CA",
    "KeyAlgorithm": "RSA-2048",
    "KeyUsages": [
      {
        "Name": "DIGITAL_SIGNATURE"
      },
      {
        "Name": "KEY_ENCIPHERMENT"
      }
    ],
    "ManagedBy": "",
    "NotAfter": "2027-08-06T07:46:54Z",
    "NotBefore": "2026-08-06T07:46:54Z",
    "Options": {
      "CertificateTransparencyLoggingPreference": "ENABLED",
      "Export": "DISABLED"
    },
    "RenewalEligibility": "INELIGIBLE",
    "RenewalSummary": null,
    "RevocationReason": "",
    "RevokedAt": null,
    "Serial": "4a4a3b7eefa5a788de7c47ab83a4da3f",
    "SignatureAlgorithm": "SHA256WITHECDSA",
    "Status": "ISSUED",
    "Subject": "CN=cli-test.example.com",
    "SubjectAlternativeNames": [
      "cli-test.example.com"
    ],
    "Type": "AMAZON_ISSUED"
  },
  "ResultMetadata": {}
}