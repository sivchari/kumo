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
  "import_description_bad_character": {
    "Code": "ValidationException",
    "Message": "1 validation error detected: Value 'not allowed!' at 'keyMaterialDescription' failed to satisfy constraint: Member must satisfy regular expression pattern: ^[a-zA-Z0-9:/_\\s.-]+$"
  },
  "import_description_too_long": {
    "Code": "ValidationException",
    "Message": "1 validation error detected: Value 'ddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd' at 'keyMaterialDescription' failed to satisfy constraint: Member must have length less than or equal to 256"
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
  "import_expiration_model_omitted": {
    "Code": "ValidationException",
    "Message": "ValidTo is required when ExpirationModel is KEY_MATERIAL_EXPIRES."
  },
  "import_expires_without_valid_to": {
    "Code": "ValidationException",
    "Message": "ValidTo is required when ExpirationModel is KEY_MATERIAL_EXPIRES."
  },
  "import_garbage_token": {
    "Code": "InvalidImportTokenException",
    "Message": "The provided import token is invalid or is associated with a different KMS key."
  },
  "import_hmac_too_long": {
    "Code": "IncorrectKeyMaterialException",
    "Message": "The key material does not meet the requirements of HMAC_256: it must be between 256 and 1024 bits long."
  },
  "import_hmac_too_short": {
    "Code": "IncorrectKeyMaterialException",
    "Message": "The key material does not meet the requirements of HMAC_256: it must be between 256 and 1024 bits long."
  },
  "import_import_type_on_asymmetric": {
    "Code": "UnsupportedOperationException",
    "Message": "ImportType, KeyMaterialDescription and KeyMaterialId are only supported for symmetric encryption KMS keys."
  },
  "import_material_id_not_hex": {
    "Code": "ValidationException",
    "Message": "1 validation error detected: Value 'zzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzz' at 'keyMaterialId' failed to satisfy constraint: Member must satisfy regular expression pattern: ^[a-f0-9]+$"
  },
  "import_material_id_too_short": {
    "Code": "ValidationException",
    "Message": "1 validation error detected: Value 'abc' at 'keyMaterialId' failed to satisfy constraint: Member must have length equal to 64"
  },
  "import_new_material_again": {
    "Code": "IncorrectKeyMaterialException",
    "Message": "Expected new key material, but the key material is already associated with the KMS key."
  },
  "import_not_found": {
    "Code": "NotFoundException",
    "Message": "Key 00000000-0000-0000-0000-000000000000 is not found."
  },
  "import_pending_deletion": {
    "Code": "KMSInvalidStateException",
    "Message": "\u003cKEY_ARN\u003e is pending deletion."
  },
  "import_short_material": {
    "Code": "IncorrectKeyMaterialException",
    "Message": "The key material does not meet the requirements of SYMMETRIC_DEFAULT: it must be 256 bits long."
  },
  "import_tampered_key_wrap": {
    "Code": "InvalidCiphertextException",
    "Message": "The encrypted key material could not be decrypted with the wrapping key."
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
  "import_unknown_import_type": {
    "Code": "ValidationException",
    "Message": "1 validation error detected: Value 'SOMETIMES' at 'importType' failed to satisfy constraint: Member must satisfy enum value set: [NEW_KEY_MATERIAL, EXISTING_KEY_MATERIAL]"
  },
  "import_valid_to_beyond_365_days": {
    "Code": "ValidationException",
    "Message": "ValidTo must be within 365 days of the request."
  },
  "import_valid_to_in_past": {
    "Code": "ValidationException",
    "Message": "ValidTo must be a future date and time."
  },
  "import_wrong_curve": {
    "Code": "IncorrectKeyMaterialException",
    "Message": "The key material does not meet the requirements of ECC_NIST_P384: the private key does not match the key spec."
  },
  "import_wrong_key_type": {
    "Code": "IncorrectKeyMaterialException",
    "Message": "The key material does not meet the requirements of RSA_2048: it is not a valid PKCS#8 private key."
  },
  "import_wrong_rsa_size": {
    "Code": "IncorrectKeyMaterialException",
    "Message": "The key material does not meet the requirements of RSA_2048: the private key does not match the key spec."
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
  "parameters_p521_oaep": {
    "Code": "UnsupportedOperationException",
    "Message": "ECC_NIST_P521 key material cannot be wrapped with an RSA_2048 wrapping key and an RSAES_OAEP algorithm."
  },
  "parameters_pkcs1_algorithm": {
    "Code": "UnsupportedOperationException",
    "Message": "AWS KMS does not support the RSAES_PKCS1_V1_5 wrapping algorithm."
  },
  "parameters_sm2": {
    "Code": "UnsupportedOperationException",
    "Message": "The SM2 wrapping algorithm and key spec are only available in the China Regions."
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