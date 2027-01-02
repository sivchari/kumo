{
  "dry_run": {
    "Code": "DryRunOperationException",
    "Message": "The request would have succeeded, but the DryRun option is set."
  },
  "not_a_public_key": {
    "Code": "ValidationException",
    "Message": "The public key must be a DER-encoded public key on the same elliptic curve as the KMS key."
  },
  "other_curve": {
    "Code": "ValidationException",
    "Message": "The public key must be a DER-encoded public key on the same elliptic curve as the KMS key."
  },
  "rsa_public_key": {
    "Code": "ValidationException",
    "Message": "The public key must be a DER-encoded public key on the same elliptic curve as the KMS key."
  },
  "signing_key": {
    "Code": "InvalidKeyUsageException",
    "Message": "\u003cKEY_ARN\u003e key usage is SIGN_VERIFY which is not valid for DeriveSharedSecret."
  },
  "unknown_algorithm": {
    "Code": "ValidationException",
    "Message": "1 validation error detected: Value 'DH' at 'keyAgreementAlgorithm' failed to satisfy constraint: Member must satisfy enum value set: [ECDH]"
  }
}