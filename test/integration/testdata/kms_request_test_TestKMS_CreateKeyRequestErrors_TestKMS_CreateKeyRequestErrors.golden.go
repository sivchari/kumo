{
  "cloudhsm_origin": {
    "Code": "UnsupportedOperationException",
    "Message": "kumo does not support custom key stores."
  },
  "custom_key_store": {
    "Code": "UnsupportedOperationException",
    "Message": "kumo does not support custom key stores."
  },
  "data_key_for_recipient": {
    "Code": "UnsupportedOperationException",
    "Message": "kumo does not support Nitro enclave recipients."
  },
  "ecc_for_encryption": {
    "Code": "ValidationException",
    "Message": "KeyUsage ENCRYPT_DECRYPT is not compatible with KeySpec ECC_NIST_P256."
  },
  "random_for_recipient": {
    "Code": "UnsupportedOperationException",
    "Message": "kumo does not support Nitro enclave recipients."
  },
  "rsa_without_usage": {
    "Code": "ValidationException",
    "Message": "You must specify a KeyUsage value for all KMS keys except for symmetric encryption keys."
  },
  "symmetric_for_signing": {
    "Code": "ValidationException",
    "Message": "KeyUsage SIGN_VERIFY is not compatible with KeySpec SYMMETRIC_DEFAULT."
  },
  "two_key_specs": {
    "Code": "ValidationException",
    "Message": "You cannot specify KeySpec and CustomerMasterKeySpec with different values."
  },
  "unknown_key_spec": {
    "Code": "ValidationException",
    "Message": "1 validation error detected: Value 'RSA_1024' at 'keySpec' failed to satisfy constraint: Member must satisfy the KeySpec enum value set"
  },
  "unknown_origin": {
    "Code": "ValidationException",
    "Message": "1 validation error detected: Value 'ELSEWHERE' at 'origin' failed to satisfy constraint: Member must satisfy enum value set: [AWS_KMS, EXTERNAL, AWS_CLOUDHSM, EXTERNAL_KEY_STORE]"
  },
  "unsupported_key_spec": {
    "Code": "UnsupportedOperationException",
    "Message": "KeySpec ECC_SECG_P256K1 is not supported."
  }
}