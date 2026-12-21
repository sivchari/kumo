{
  "import_existing_unknown_material": {
    "Code": "IncorrectKeyMaterialException",
    "Message": "The key material is not the same key material that was previously imported into the KMS key."
  },
  "import_existing_wrong_id": {
    "Code": "IncorrectKeyMaterialException",
    "Message": "The KeyMaterialId does not match the key material being imported."
  },
  "import_new_pending_same_material": {
    "Code": "IncorrectKeyMaterialException",
    "Message": "Expected new key material, but the key material is already associated with the KMS key."
  },
  "import_new_same_material": {
    "Code": "IncorrectKeyMaterialException",
    "Message": "Expected new key material, but the key material is already associated with the KMS key."
  },
  "import_new_while_pending": {
    "Code": "KMSInvalidStateException",
    "Message": "\u003cKEY_ARN\u003e already has key material in PENDING_ROTATION state. Delete it or rotate the key before importing other new key material."
  },
  "import_new_with_key_material_id": {
    "Code": "ValidationException",
    "Message": "KeyMaterialId cannot be specified with ImportType NEW_KEY_MATERIAL."
  },
  "list_asymmetric": {
    "Code": "UnsupportedOperationException",
    "Message": "\u003cKEY_ARN\u003e does not support key rotation; only symmetric encryption KMS keys do."
  },
  "list_hmac": {
    "Code": "UnsupportedOperationException",
    "Message": "\u003cKEY_ARN\u003e does not support key rotation; only symmetric encryption KMS keys do."
  },
  "list_invalid_marker": {
    "Code": "InvalidMarkerException",
    "Message": "The marker is not valid."
  },
  "list_limit_too_large": {
    "Code": "ValidationException",
    "Message": "1 validation error detected: Value '1001' at 'limit' failed to satisfy constraint: Member must have value less than or equal to 1000"
  },
  "list_limit_zero": {
    "Code": "ValidationException",
    "Message": "1 validation error detected: Value '0' at 'limit' failed to satisfy constraint: Member must have value greater than or equal to 1"
  },
  "list_not_found": {
    "Code": "NotFoundException",
    "Message": "Key 00000000-0000-0000-0000-000000000000 is not found."
  },
  "list_pending_deletion": {
    "Code": "KMSInvalidStateException",
    "Message": "\u003cKEY_ARN\u003e is pending deletion."
  },
  "list_unknown_include": {
    "Code": "ValidationException",
    "Message": "1 validation error detected: Value 'SOME' at 'includeKeyMaterial' failed to satisfy constraint: Member must satisfy enum value set: [ALL_KEY_MATERIAL, ROTATIONS_ONLY]"
  },
  "rotate_asymmetric": {
    "Code": "UnsupportedOperationException",
    "Message": "\u003cKEY_ARN\u003e does not support on-demand key rotation; only symmetric encryption KMS keys do."
  },
  "rotate_disabled": {
    "Code": "DisabledException",
    "Message": "\u003cKEY_ARN\u003e is disabled."
  },
  "rotate_hmac": {
    "Code": "UnsupportedOperationException",
    "Message": "\u003cKEY_ARN\u003e does not support on-demand key rotation; only symmetric encryption KMS keys do."
  },
  "rotate_imported_without_pending": {
    "Code": "KMSInvalidStateException",
    "Message": "\u003cKEY_ARN\u003e has no key material in PENDING_ROTATION state. Import new key material with ImportType NEW_KEY_MATERIAL before rotating the key."
  },
  "rotate_not_found": {
    "Code": "NotFoundException",
    "Message": "Key 00000000-0000-0000-0000-000000000000 is not found."
  },
  "rotate_pending_deletion": {
    "Code": "KMSInvalidStateException",
    "Message": "\u003cKEY_ARN\u003e is pending deletion."
  },
  "rotate_pending_import": {
    "Code": "KMSInvalidStateException",
    "Message": "\u003cKEY_ARN\u003e is pending import."
  }
}