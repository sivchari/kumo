{
  "decrypt_pair_unsupported": {
    "Code": "UnsupportedOperationException",
    "Message": "kumo does not support encryption with asymmetric KMS keys."
  },
  "decrypt_rsa_algorithm_symmetric": {
    "Code": "InvalidKeyUsageException",
    "Message": "Algorithm RSAES_OAEP_SHA_1 is incompatible with key spec SYMMETRIC_DEFAULT."
  },
  "decrypt_too_much": {
    "Code": "ValidationException",
    "Message": "1 validation error detected: Value at 'ciphertextBlob' failed to satisfy constraint: Member must have length less than or equal to 6144"
  },
  "encrypt_nothing": {
    "Code": "ValidationException",
    "Message": "1 validation error detected: Value at 'plaintext' failed to satisfy constraint: Member must have length greater than or equal to 1"
  },
  "encrypt_pair_default_algorithm": {
    "Code": "InvalidKeyUsageException",
    "Message": "Algorithm SYMMETRIC_DEFAULT is incompatible with key spec RSA_2048."
  },
  "encrypt_pair_unsupported": {
    "Code": "UnsupportedOperationException",
    "Message": "kumo does not support encryption with asymmetric KMS keys."
  },
  "encrypt_rsa_algorithm_symmetric": {
    "Code": "InvalidKeyUsageException",
    "Message": "Algorithm RSAES_OAEP_SHA_256 is incompatible with key spec SYMMETRIC_DEFAULT."
  },
  "encrypt_too_much": {
    "Code": "ValidationException",
    "Message": "1 validation error detected: Value at 'plaintext' failed to satisfy constraint: Member must have length less than or equal to 4096"
  },
  "encrypt_unknown_algorithm": {
    "Code": "ValidationException",
    "Message": "1 validation error detected: Value 'AES_ECB' at 'encryptionAlgorithm' failed to satisfy constraint: Member must satisfy enum value set: [SYMMETRIC_DEFAULT, RSAES_OAEP_SHA_1, RSAES_OAEP_SHA_256, SM2PKE]"
  },
  "re_encrypt_unknown_destination": {
    "Code": "ValidationException",
    "Message": "1 validation error detected: Value 'AES_ECB' at 'destinationEncryptionAlgorithm' failed to satisfy constraint: Member must satisfy enum value set: [SYMMETRIC_DEFAULT, RSAES_OAEP_SHA_1, RSAES_OAEP_SHA_256, SM2PKE]"
  },
  "re_encrypt_wrong_destination": {
    "Code": "InvalidKeyUsageException",
    "Message": "Algorithm RSAES_OAEP_SHA_256 is incompatible with key spec SYMMETRIC_DEFAULT."
  },
  "re_encrypt_wrong_source": {
    "Code": "InvalidKeyUsageException",
    "Message": "Algorithm RSAES_OAEP_SHA_256 is incompatible with key spec SYMMETRIC_DEFAULT."
  }
}