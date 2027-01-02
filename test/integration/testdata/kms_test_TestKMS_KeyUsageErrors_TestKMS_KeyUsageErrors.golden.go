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
    "Message": "Signing algorithm is incompatible with the ECC key."
  },
  "sign_rsa_with_ecdsa": {
    "Code": "InvalidKeyUsageException",
    "Message": "Signing algorithm is incompatible with the RSA key."
  },
  "sign_with_encryption_key": {
    "Code": "InvalidKeyUsageException",
    "Message": "\u003cKEY_ARN\u003e key usage is ENCRYPT_DECRYPT which is not valid for Sign."
  },
  "verify_rsa_with_ecdsa": {
    "Code": "InvalidKeyUsageException",
    "Message": "Signing algorithm is incompatible with the RSA key."
  },
  "verify_with_encryption_key": {
    "Code": "InvalidKeyUsageException",
    "Message": "\u003cKEY_ARN\u003e key usage is ENCRYPT_DECRYPT which is not valid for Verify."
  }
}