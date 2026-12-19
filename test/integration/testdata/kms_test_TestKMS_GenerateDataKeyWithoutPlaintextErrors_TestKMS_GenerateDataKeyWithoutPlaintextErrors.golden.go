{
  "asymmetric_encryption": {
    "Code": "UnsupportedOperationException",
    "Message": "\u003cKEY_ARN\u003e is an asymmetric KMS key; data keys can only be generated under symmetric encryption KMS keys."
  },
  "both_spec_and_bytes": {
    "Code": "ValidationException",
    "Message": "You must specify either the KeySpec or the NumberOfBytes parameter (but not both)."
  },
  "disabled_key": {
    "Code": "DisabledException",
    "Message": "\u003cKEY_ARN\u003e is disabled."
  },
  "invalid_key_spec": {
    "Code": "ValidationException",
    "Message": "1 validation error detected: Value 'AES_512' at 'keySpec' failed to satisfy constraint: Member must satisfy enum value set: [AES_256, AES_128]"
  },
  "neither_spec_nor_bytes": {
    "Code": "ValidationException",
    "Message": "You must specify either the KeySpec or the NumberOfBytes parameter (but not both)."
  },
  "not_found": {
    "Code": "NotFoundException",
    "Message": "Key 00000000-0000-0000-0000-000000000000 is not found."
  },
  "number_of_bytes_too_many": {
    "Code": "ValidationException",
    "Message": "1 validation error detected: Value '1025' at 'numberOfBytes' failed to satisfy constraint: Member must have value less than or equal to 1024"
  },
  "number_of_bytes_zero": {
    "Code": "ValidationException",
    "Message": "1 validation error detected: Value '0' at 'numberOfBytes' failed to satisfy constraint: Member must have value greater than or equal to 1"
  },
  "signing_key": {
    "Code": "InvalidKeyUsageException",
    "Message": "\u003cKEY_ARN\u003e key usage is SIGN_VERIFY which is not valid for GenerateDataKeyWithoutPlaintext."
  }
}