{
  "altered_mac": {
    "Code": "KMSInvalidMacException",
    "Message": "The MAC was not generated for the specified message, MAC algorithm, and key."
  },
  "altered_message": {
    "Code": "KMSInvalidMacException",
    "Message": "The MAC was not generated for the specified message, MAC algorithm, and key."
  },
  "disabled": {
    "Code": "DisabledException",
    "Message": "\u003cKEY_ARN\u003e is disabled."
  },
  "dry_run": {
    "Code": "DryRunOperationException",
    "Message": "The request would have succeeded, but the DryRun option is set."
  },
  "message_too_long": {
    "Code": "ValidationException",
    "Message": "1 validation error detected: Value at 'message' failed to satisfy constraint: Member must have length less than or equal to 4096"
  },
  "not_an_hmac_key": {
    "Code": "InvalidKeyUsageException",
    "Message": "\u003cKEY_ARN\u003e key usage is ENCRYPT_DECRYPT which is not valid for GenerateMac."
  },
  "other_algorithm": {
    "Code": "InvalidKeyUsageException",
    "Message": "Algorithm HMAC_SHA_512 is incompatible with key spec HMAC_256."
  },
  "unknown_algorithm": {
    "Code": "ValidationException",
    "Message": "1 validation error detected: Value 'HMAC_MD5' at 'macAlgorithm' failed to satisfy constraint: Member must satisfy enum value set: [HMAC_SHA_224, HMAC_SHA_256, HMAC_SHA_384, HMAC_SHA_512]"
  }
}