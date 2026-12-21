{
  "delete_material_aws_kms_origin": {
    "Code": "UnsupportedOperationException",
    "Message": "\u003cKEY_ARN\u003e origin is AWS_KMS which is not valid for this operation."
  },
  "delete_material_not_found": {
    "Code": "NotFoundException",
    "Message": "Key 00000000-0000-0000-0000-000000000000 is not found."
  },
  "delete_material_unknown_id": {
    "Code": "NotFoundException",
    "Message": "Key material 0000000000000000000000000000000000000000000000000000000000000000 is not found."
  },
  "disable_pending_import": {
    "Code": "KMSInvalidStateException",
    "Message": "\u003cKEY_ARN\u003e is pending import."
  },
  "enable_pending_import": {
    "Code": "KMSInvalidStateException",
    "Message": "\u003cKEY_ARN\u003e is pending import."
  },
  "generate_data_key_pending_import": {
    "Code": "KMSInvalidStateException",
    "Message": "\u003cKEY_ARN\u003e is pending import."
  },
  "import_aws_kms_origin": {
    "Code": "UnsupportedOperationException",
    "Message": "\u003cKEY_ARN\u003e origin is AWS_KMS which is not valid for this operation."
  },
  "import_different_material": {
    "Code": "IncorrectKeyMaterialException",
    "Message": "The key material is not the same key material that was previously imported into the KMS key."
  },
  "import_does_not_expire_with_valid_to": {
    "Code": "ValidationException",
    "Message": "ValidTo must be omitted when ExpirationModel is KEY_MATERIAL_DOES_NOT_EXPIRE."
  },
  "import_existing_without_history": {
    "Code": "IncorrectKeyMaterialException",
    "Message": "No key material has been imported into the KMS key, so there is none to reimport."
  },
  "import_expires_without_valid_to": {
    "Code": "ValidationException",
    "Message": "ValidTo is required when ExpirationModel is KEY_MATERIAL_EXPIRES."
  },
  "import_garbage_token": {
    "Code": "InvalidImportTokenException",
    "Message": "The provided import token is invalid or is associated with a different KMS key."
  },
  "import_import_type_on_asymmetric": {
    "Code": "UnsupportedOperationException",
    "Message": "ImportType, KeyMaterialDescription and KeyMaterialId are only supported for symmetric encryption KMS keys."
  },
  "import_new_material_again": {
    "Code": "IncorrectKeyMaterialException",
    "Message": "Expected new key material, but the key material is already associated with the KMS key."
  },
  "import_not_found": {
    "Code": "NotFoundException",
    "Message": "Key 00000000-0000-0000-0000-000000000000 is not found."
  },
  "import_short_material": {
    "Code": "IncorrectKeyMaterialException",
    "Message": "The key material does not meet the requirements of SYMMETRIC_DEFAULT: it must be 256 bits long."
  },
  "import_token_of_other_key": {
    "Code": "InvalidImportTokenException",
    "Message": "The provided import token is invalid or is associated with a different KMS key."
  },
  "import_undecryptable_material": {
    "Code": "InvalidCiphertextException",
    "Message": "The encrypted key material could not be decrypted with the wrapping key."
  },
  "import_unknown_expiration_model": {
    "Code": "ValidationException",
    "Message": "1 validation error detected: Value 'SOMETIMES' at 'expirationModel' failed to satisfy constraint: Member must satisfy enum value set: [KEY_MATERIAL_EXPIRES, KEY_MATERIAL_DOES_NOT_EXPIRE]"
  },
  "import_valid_to_beyond_365_days": {
    "Code": "ValidationException",
    "Message": "ValidTo must be within 365 days of the request."
  },
  "import_valid_to_in_past": {
    "Code": "ValidationException",
    "Message": "ValidTo must be a future date and time."
  },
  "import_wrong_key_type": {
    "Code": "IncorrectKeyMaterialException",
    "Message": "The key material does not meet the requirements of RSA_2048: it is not a valid PKCS#8 private key."
  },
  "parameters_aws_kms_origin": {
    "Code": "UnsupportedOperationException",
    "Message": "\u003cKEY_ARN\u003e origin is AWS_KMS which is not valid for this operation."
  },
  "parameters_not_found": {
    "Code": "NotFoundException",
    "Message": "Key 00000000-0000-0000-0000-000000000000 is not found."
  },
  "parameters_oaep_for_rsa_key": {
    "Code": "UnsupportedOperationException",
    "Message": "RSA private key material can only be wrapped with an RSA_AES_KEY_WRAP algorithm."
  },
  "parameters_pkcs1_algorithm": {
    "Code": "UnsupportedOperationException",
    "Message": "AWS KMS does not support the RSAES_PKCS1_V1_5 wrapping algorithm."
  },
  "parameters_unknown_algorithm": {
    "Code": "ValidationException",
    "Message": "1 validation error detected: Value 'AES_GCM' at 'wrappingAlgorithm' failed to satisfy constraint: Member must satisfy enum value set: [RSAES_PKCS1_V1_5, RSAES_OAEP_SHA_1, RSAES_OAEP_SHA_256, RSA_AES_KEY_WRAP_SHA_1, RSA_AES_KEY_WRAP_SHA_256, SM2PKE]"
  },
  "parameters_unknown_spec": {
    "Code": "ValidationException",
    "Message": "1 validation error detected: Value 'RSA_1024' at 'wrappingKeySpec' failed to satisfy constraint: Member must satisfy enum value set: [RSA_2048, RSA_3072, RSA_4096, SM2]"
  },
  "rotation_pending_import": {
    "Code": "UnsupportedOperationException",
    "Message": "\u003cKEY_ARN\u003e does not support automatic key rotation; only symmetric encryption KMS keys with KMS-generated key material do."
  },
  "sign_pending_import": {
    "Code": "KMSInvalidStateException",
    "Message": "\u003cKEY_ARN\u003e is pending import."
  }
}