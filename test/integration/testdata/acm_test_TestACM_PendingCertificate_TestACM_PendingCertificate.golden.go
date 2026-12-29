{
  "CertificateArn": "arn:aws:acm:us-east-1:000000000000:certificate/49e88033-fd57-4d79-b7d8-7c5e30fed65b",
  "CertificateAuthorityArn": null,
  "CreatedAt": "2026-12-29T00:38:27.918Z",
  "DomainName": "pending.acm.example.com",
  "DomainValidationOptions": [
    {
      "DomainName": "pending.acm.example.com",
      "HttpRedirect": null,
      "ResourceRecord": null,
      "ValidationDomain": "example.com",
      "ValidationEmails": [
        "admin@example.com",
        "administrator@example.com",
        "hostmaster@example.com",
        "postmaster@example.com",
        "webmaster@example.com"
      ],
      "ValidationMethod": "EMAIL",
      "ValidationStatus": "PENDING_VALIDATION"
    },
    {
      "DomainName": "www.pending.acm.example.com",
      "HttpRedirect": null,
      "ResourceRecord": null,
      "ValidationDomain": "pending.acm.example.com",
      "ValidationEmails": [
        "admin@pending.acm.example.com",
        "administrator@pending.acm.example.com",
        "hostmaster@pending.acm.example.com",
        "postmaster@pending.acm.example.com",
        "webmaster@pending.acm.example.com"
      ],
      "ValidationMethod": "EMAIL",
      "ValidationStatus": "PENDING_VALIDATION"
    }
  ],
  "ExtendedKeyUsages": null,
  "FailureReason": "",
  "ImportedAt": null,
  "InUseBy": null,
  "IssuedAt": null,
  "Issuer": null,
  "KeyAlgorithm": "RSA-2048",
  "KeyUsages": null,
  "ManagedBy": "CLOUDFRONT",
  "NotAfter": null,
  "NotBefore": null,
  "Options": {
    "CertificateTransparencyLoggingPreference": "ENABLED",
    "Export": "DISABLED"
  },
  "RenewalEligibility": "INELIGIBLE",
  "RenewalSummary": null,
  "RevocationReason": "",
  "RevokedAt": null,
  "Serial": "9fe22fcdad1b8e31eca41f60a7785d09",
  "SignatureAlgorithm": null,
  "Status": "PENDING_VALIDATION",
  "Subject": "CN=pending.acm.example.com",
  "SubjectAlternativeNames": [
    "pending.acm.example.com",
    "www.pending.acm.example.com"
  ],
  "Type": "AMAZON_ISSUED"
}