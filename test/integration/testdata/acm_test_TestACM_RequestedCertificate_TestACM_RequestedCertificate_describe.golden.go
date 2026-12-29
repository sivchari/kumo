{
  "CertificateArn": "arn:aws:acm:us-east-1:000000000000:certificate/70517f9b-84c0-45e7-ac21-635463c21ff7",
  "CertificateAuthorityArn": null,
  "CreatedAt": "2026-12-29T00:38:26.737Z",
  "DomainName": "requested.acm.example.com",
  "DomainValidationOptions": [
    {
      "DomainName": "requested.acm.example.com",
      "HttpRedirect": null,
      "ResourceRecord": {
        "Name": "_e084d0a2724a0333aba4e9c1c16140f9.requested.acm.example.com.",
        "Type": "CNAME",
        "Value": "_ccd7f98b646a9287905f215aa91ad30a.furxifoykj.acm-validations.aws."
      },
      "ValidationDomain": "requested.acm.example.com",
      "ValidationEmails": null,
      "ValidationMethod": "DNS",
      "ValidationStatus": "SUCCESS"
    },
    {
      "DomainName": "*.requested.acm.example.com",
      "HttpRedirect": null,
      "ResourceRecord": {
        "Name": "_e084d0a2724a0333aba4e9c1c16140f9.requested.acm.example.com.",
        "Type": "CNAME",
        "Value": "_ccd7f98b646a9287905f215aa91ad30a.furxifoykj.acm-validations.aws."
      },
      "ValidationDomain": "*.requested.acm.example.com",
      "ValidationEmails": null,
      "ValidationMethod": "DNS",
      "ValidationStatus": "SUCCESS"
    },
    {
      "DomainName": "www.requested.acm.example.com",
      "HttpRedirect": null,
      "ResourceRecord": {
        "Name": "_adce708aba115924f6bb586cf7529dfc.www.requested.acm.example.com.",
        "Type": "CNAME",
        "Value": "_8a88917974967d6670381f3113a8c470.lccibkficg.acm-validations.aws."
      },
      "ValidationDomain": "www.requested.acm.example.com",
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
  "IssuedAt": "2026-12-29T00:38:26.737Z",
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
  "NotAfter": "2027-12-29T00:38:26Z",
  "NotBefore": "2026-12-29T00:38:26Z",
  "Options": {
    "CertificateTransparencyLoggingPreference": "ENABLED",
    "Export": "DISABLED"
  },
  "RenewalEligibility": "INELIGIBLE",
  "RenewalSummary": null,
  "RevocationReason": "",
  "RevokedAt": null,
  "Serial": "1fd3d22e38a4b89be9f01dbc67dca347",
  "SignatureAlgorithm": "SHA256WITHECDSA",
  "Status": "ISSUED",
  "Subject": "CN=requested.acm.example.com",
  "SubjectAlternativeNames": [
    "requested.acm.example.com",
    "*.requested.acm.example.com",
    "www.requested.acm.example.com"
  ],
  "Type": "AMAZON_ISSUED"
}