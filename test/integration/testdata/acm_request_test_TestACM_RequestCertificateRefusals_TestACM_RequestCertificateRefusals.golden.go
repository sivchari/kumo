[
  {
    "Case": "not a domain name",
    "Code": "ValidationException",
    "Message": "\"not a domain!\" is not a domain name"
  },
  {
    "Case": "a single label",
    "Code": "ValidationException",
    "Message": "\"localhost\" is not a domain name"
  },
  {
    "Case": "DomainName over 64 characters",
    "Code": "ValidationException",
    "Message": "The first domain name can be no longer than 64 characters."
  },
  {
    "Case": "alternative name over 253 characters",
    "Code": "ValidationException",
    "Message": "\"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa.aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa.aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa.aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa.com\" is not a domain name"
  },
  {
    "Case": "empty alternative name",
    "Code": "ValidationException",
    "Message": "\"\" is not a domain name"
  },
  {
    "Case": "101 names",
    "Code": "ValidationException",
    "Message": "A certificate can have at most 100 domain names"
  },
  {
    "Case": "token over 32 characters",
    "Code": "ValidationException",
    "Message": "IdempotencyToken must be 1 to 32 letters, digits or underscores"
  },
  {
    "Case": "token with a hyphen",
    "Code": "ValidationException",
    "Message": "IdempotencyToken must be 1 to 32 letters, digits or underscores"
  },
  {
    "Case": "unknown ValidationMethod",
    "Code": "ValidationException",
    "Message": "ValidationMethod must be one of DNS, EMAIL, HTTP"
  },
  {
    "Case": "unknown transparency preference",
    "Code": "ValidationException",
    "Message": "CertificateTransparencyLoggingPreference must be one of ENABLED, DISABLED"
  },
  {
    "Case": "unknown Export",
    "Code": "ValidationException",
    "Message": "Export must be one of ENABLED, DISABLED"
  },
  {
    "Case": "unknown ManagedBy",
    "Code": "ValidationException",
    "Message": "ManagedBy must be one of CLOUDFRONT"
  },
  {
    "Case": "validation domain of another name",
    "Code": "InvalidDomainValidationOptionsException",
    "Message": "The domain specified in ValidationOptions, other.example.com, is not the PrimaryDomain or part of SubjectAlternativeNames."
  },
  {
    "Case": "validation domain that is no superdomain",
    "Code": "InvalidDomainValidationOptionsException",
    "Message": "The validation domain, cm.example.com, must be a superdomain of the requested domain, refused.acm.example.com."
  },
  {
    "Case": "not a certificate authority ARN",
    "Code": "ValidationException",
    "Message": "CertificateAuthorityArn \"arn:aws:acm:us-east-1:000000000000:certificate/x\" is not the ARN of a private CA"
  }
]