{
  "asymmetric_same_usage_other_spec": {
    "Code": "",
    "Message": ""
  },
  "asymmetric_to_symmetric": {
    "Code": "ValidationException",
    "Message": "The new target KMS key must be the same type and have the same key usage as the current target KMS key: \u003cKEY_ARN\u003e is RSA_2048 with key usage ENCRYPT_DECRYPT, and \u003cKEY_ARN\u003e is SYMMETRIC_DEFAULT with key usage ENCRYPT_DECRYPT."
  },
  "asymmetric_usage_mismatch": {
    "Code": "ValidationException",
    "Message": "The new target KMS key must be the same type and have the same key usage as the current target KMS key: \u003cKEY_ARN\u003e is RSA_2048 with key usage SIGN_VERIFY, and \u003cKEY_ARN\u003e is RSA_2048 with key usage ENCRYPT_DECRYPT."
  },
  "hmac_to_symmetric": {
    "Code": "ValidationException",
    "Message": "The new target KMS key must be the same type and have the same key usage as the current target KMS key: \u003cKEY_ARN\u003e is HMAC_256 with key usage GENERATE_VERIFY_MAC, and \u003cKEY_ARN\u003e is SYMMETRIC_DEFAULT with key usage ENCRYPT_DECRYPT."
  },
  "symmetric_to_asymmetric": {
    "Code": "ValidationException",
    "Message": "The new target KMS key must be the same type and have the same key usage as the current target KMS key: \u003cKEY_ARN\u003e is SYMMETRIC_DEFAULT with key usage ENCRYPT_DECRYPT, and \u003cKEY_ARN\u003e is RSA_2048 with key usage SIGN_VERIFY."
  },
  "symmetric_to_symmetric": {
    "Code": "",
    "Message": ""
  }
}