{
  "encrypt_with_signing_key": {
    "Code": "InvalidKeyUsageException",
    "Message": "\u003cKEY_ARN\u003e key usage is SIGN_VERIFY which is not valid for Encrypt."
  },
  "generate_data_key_with_signing_key": {
    "Code": "InvalidKeyUsageException",
    "Message": "\u003cKEY_ARN\u003e key usage is SIGN_VERIFY which is not valid for GenerateDataKey."
  },
  "sign_ecc_with_rsa": {
    "Code": "InvalidKeyUsageException",
    "Message": "Algorithm RSASSA_PSS_SHA_256 is incompatible with key spec ECC_NIST_P256."
  },
  "sign_rsa_with_ecdsa": {
    "Code": "InvalidKeyUsageException",
    "Message": "Algorithm ECDSA_SHA_256 is incompatible with key spec RSA_2048."
  },
  "sign_with_encryption_key": {
    "Code": "InvalidKeyUsageException",
    "Message": "\u003cKEY_ARN\u003e key usage is ENCRYPT_DECRYPT which is not valid for Sign."
  },
  "verify_rsa_with_ecdsa": {
    "Code": "InvalidKeyUsageException",
    "Message": "Algorithm ECDSA_SHA_256 is incompatible with key spec RSA_2048."
  },
  "verify_with_encryption_key": {
    "Code": "InvalidKeyUsageException",
    "Message": "\u003cKEY_ARN\u003e key usage is ENCRYPT_DECRYPT which is not valid for Verify."
  }
}