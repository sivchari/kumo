{
  "CertificateArn": "arn:aws:acm:us-east-1:000000000000:certificate/c0142ae0-0c38-46d0-93de-0a9b52b4ab2d",
  "CertificateAuthorityArn": "arn:aws:acm-pca:us-east-1:000000000000:certificate-authority/ab77b646-09a3-4f24-b974-b57b2deb9fb8",
  "CreatedAt": "2026-12-29T02:03:23.568Z",
  "DomainName": "private.acm.example.com",
  "DomainValidationOptions": null,
  "ExtendedKeyUsages": [
    {
      "Name": "TLS_WEB_SERVER_AUTHENTICATION",
      "OID": "1.3.6.1.5.5.7.3.1"
    },
    {
      "Name": "TLS_WEB_CLIENT_AUTHENTICATION",
      "OID": "1.3.6.1.5.5.7.3.2"
    }
  ],
  "FailureReason": "",
  "ImportedAt": null,
  "InUseBy": null,
  "IssuedAt": "2026-12-29T02:03:23.568Z",
  "Issuer": "kumo acm private root",
  "KeyAlgorithm": "EC-prime256v1",
  "KeyUsages": [
    {
      "Name": "DIGITAL_SIGNATURE"
    },
    {
      "Name": "KEY_AGREEMENT"
    }
  ],
  "ManagedBy": "",
  "NotAfter": "2028-01-28T02:03:23Z",
  "NotBefore": "2026-12-29T01:03:23Z",
  "Options": null,
  "RenewalEligibility": "INELIGIBLE",
  "RenewalSummary": null,
  "RevocationReason": "",
  "RevokedAt": null,
  "Serial": "4a:f9:17:60:d5:b6:f0:d2:45:5f:d2:2b:b1:ea:d3:a9",
  "SignatureAlgorithm": "SHA256WITHECDSA",
  "Status": "ISSUED",
  "Subject": "CN=private.acm.example.com",
  "SubjectAlternativeNames": [
    "private.acm.example.com",
    "www.private.acm.example.com"
  ],
  "Type": "PRIVATE"
}