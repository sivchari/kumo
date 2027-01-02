{
  "algorithm_of_other_curve": {
    "Code": "InvalidKeyUsageException",
    "Message": "Algorithm ECDSA_SHA_384 is incompatible with key spec ECC_NIST_P256."
  },
  "algorithm_of_other_family": {
    "Code": "InvalidKeyUsageException",
    "Message": "Algorithm ECDSA_SHA_256 is incompatible with key spec RSA_2048."
  },
  "algorithm_unknown": {
    "Code": "ValidationException",
    "Message": "1 validation error detected: Value 'ECDSA_SHA_1' at 'signingAlgorithm' failed to satisfy constraint: Member must satisfy enum value set: [RSASSA_PSS_SHA_256, RSASSA_PSS_SHA_384, RSASSA_PSS_SHA_512, RSASSA_PKCS1_V1_5_SHA_256, RSASSA_PKCS1_V1_5_SHA_384, RSASSA_PKCS1_V1_5_SHA_512, ECDSA_SHA_256, ECDSA_SHA_384, ECDSA_SHA_512, SM2DSA, ML_DSA_SHAKE_256, ED25519_SHA_512, ED25519_PH_SHA_512]"
  },
  "digest_of_other_length": {
    "Code": "ValidationException",
    "Message": "Digest is invalid length for algorithm ECDSA_SHA_256."
  },
  "message_empty": {
    "Code": "ValidationException",
    "Message": "1 validation error detected: Value at 'message' failed to satisfy constraint: Member must have length greater than or equal to 1"
  },
  "message_too_long": {
    "Code": "ValidationException",
    "Message": "1 validation error detected: Value at 'message' failed to satisfy constraint: Member must have length less than or equal to 4096"
  },
  "message_type_external_mu": {
    "Code": "ValidationException",
    "Message": "Message type EXTERNAL_MU is incompatible with algorithm ECDSA_SHA_256."
  },
  "message_type_unknown": {
    "Code": "ValidationException",
    "Message": "1 validation error detected: Value 'HASHED' at 'messageType' failed to satisfy constraint: Member must satisfy enum value set: [RAW, DIGEST, EXTERNAL_MU, PRE_HASH]"
  },
  "verify_other_curve": {
    "Code": "InvalidKeyUsageException",
    "Message": "Algorithm ECDSA_SHA_512 is incompatible with key spec ECC_NIST_P256."
  },
  "verify_signature_too_long": {
    "Code": "ValidationException",
    "Message": "1 validation error detected: Value at 'signature' failed to satisfy constraint: Member must have length less than or equal to 6144"
  }
}