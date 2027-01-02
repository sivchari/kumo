{
  "disabled": {
    "Code": "DisabledException",
    "Message": "\u003cKEY_ARN\u003e is disabled."
  },
  "dry_run": {
    "Code": "DryRunOperationException",
    "Message": "The request would have succeeded, but the DryRun option is set."
  },
  "secg_curve": {
    "Code": "UnsupportedOperationException",
    "Message": "KeyPairSpec ECC_SECG_P256K1 is not supported."
  },
  "under_a_key_pair": {
    "Code": "UnsupportedOperationException",
    "Message": "\u003cKEY_ARN\u003e is an asymmetric KMS key; data keys can only be generated under symmetric encryption KMS keys."
  },
  "unknown_spec": {
    "Code": "ValidationException",
    "Message": "1 validation error detected: Value 'RSA_1024' at 'keyPairSpec' failed to satisfy constraint: Member must satisfy enum value set: [RSA_2048, RSA_3072, RSA_4096, ECC_NIST_P256, ECC_NIST_P384, ECC_NIST_P521, ECC_SECG_P256K1, SM2, ECC_NIST_EDWARDS25519]"
  }
}