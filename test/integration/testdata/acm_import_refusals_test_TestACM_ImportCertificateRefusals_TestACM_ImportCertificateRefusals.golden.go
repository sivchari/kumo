[
  {
    "Case": "certificate is not PEM",
    "Code": "ValidationException",
    "Message": "The certificate is not PEM-encoded or is not valid."
  },
  {
    "Case": "certificate block is not a certificate",
    "Code": "ValidationException",
    "Message": "The certificate is not PEM-encoded or is not valid."
  },
  {
    "Case": "two certificates",
    "Code": "ValidationException",
    "Message": "The certificate field contains more than one certificate. You can specify only one certificate in this field."
  },
  {
    "Case": "certificate too long",
    "Code": "ValidationException",
    "Message": "Certificate must be at most 32768 bytes"
  },
  {
    "Case": "private key is not PEM",
    "Code": "ValidationException",
    "Message": "Passed PEM was not a private key."
  },
  {
    "Case": "private key is encrypted",
    "Code": "ValidationException",
    "Message": "Passed PEM was not a private key."
  },
  {
    "Case": "private key of another certificate",
    "Code": "ValidationException",
    "Message": "Key provided does not match the certificate."
  },
  {
    "Case": "private key too long",
    "Code": "ValidationException",
    "Message": "PrivateKey must be at most 5120 bytes"
  },
  {
    "Case": "expired",
    "Code": "ValidationException",
    "Message": "The certificate is expired. You can Import a certificate only during its validity period."
  },
  {
    "Case": "not yet valid",
    "Code": "ValidationException",
    "Message": "The certificate is valid in the future. You can Import a certificate only during its validity period."
  },
  {
    "Case": "no issuer",
    "Code": "ValidationException",
    "Message": "The certificate's Issuer field must not be empty."
  },
  {
    "Case": "no domain name",
    "Code": "ValidationException",
    "Message": "The certificate must name a domain or an IP address."
  },
  {
    "Case": "OCSP URL too long",
    "Code": "ValidationException",
    "Message": "The OCSP authority URL must be at most 1000 characters."
  },
  {
    "Case": "version 1",
    "Code": "ValidationException",
    "Message": "The certificate must be an X.509 version 3 certificate."
  },
  {
    "Case": "algorithm differs from the CA's",
    "Code": "ValidationException",
    "Message": "The algorithm of the certificate must match the algorithm of the signing CA."
  },
  {
    "Case": "chain is not PEM",
    "Code": "ValidationException",
    "Message": "The certificate chain is not PEM-encoded or is not valid."
  },
  {
    "Case": "chain holds a key",
    "Code": "ValidationException",
    "Message": "Passed PEM is not a certificate chain."
  },
  {
    "Case": "chain has expired",
    "Code": "ValidationException",
    "Message": "A certificate in the chain is expired. You can Import a certificate only during its validity period."
  },
  {
    "Case": "chain too long",
    "Code": "ValidationException",
    "Message": "CertificateChain must be at most 2097152 bytes"
  }
]