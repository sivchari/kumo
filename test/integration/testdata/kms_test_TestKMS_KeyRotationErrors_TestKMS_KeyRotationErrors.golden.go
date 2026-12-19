{
  "disable_asymmetric_key": {
    "Code": "UnsupportedOperationException",
    "Message": "\u003cKEY_ARN\u003e does not support automatic key rotation; only symmetric encryption KMS keys with KMS-generated key material do."
  },
  "disable_disabled_key": {
    "Code": "DisabledException",
    "Message": "\u003cKEY_ARN\u003e is disabled."
  },
  "disable_not_found": {
    "Code": "NotFoundException",
    "Message": "Key 00000000-0000-0000-0000-000000000000 is not found."
  },
  "disable_pending_deletion_key": {
    "Code": "KMSInvalidStateException",
    "Message": "\u003cKEY_ARN\u003e is pending deletion."
  },
  "enable_asymmetric_key": {
    "Code": "UnsupportedOperationException",
    "Message": "\u003cKEY_ARN\u003e does not support automatic key rotation; only symmetric encryption KMS keys with KMS-generated key material do."
  },
  "enable_disabled_key": {
    "Code": "DisabledException",
    "Message": "\u003cKEY_ARN\u003e is disabled."
  },
  "enable_not_found": {
    "Code": "NotFoundException",
    "Message": "Key 00000000-0000-0000-0000-000000000000 is not found."
  },
  "enable_pending_deletion_key": {
    "Code": "KMSInvalidStateException",
    "Message": "\u003cKEY_ARN\u003e is pending deletion."
  },
  "enable_period_above_maximum": {
    "Code": "ValidationException",
    "Message": "1 validation error detected: Value '2561' at 'rotationPeriodInDays' failed to satisfy constraint: Member must have value less than or equal to 2560"
  },
  "enable_period_below_minimum": {
    "Code": "ValidationException",
    "Message": "1 validation error detected: Value '89' at 'rotationPeriodInDays' failed to satisfy constraint: Member must have value greater than or equal to 90"
  },
  "get_status_asymmetric_key": {
    "Code": "UnsupportedOperationException",
    "Message": "\u003cKEY_ARN\u003e does not support automatic key rotation; only symmetric encryption KMS keys with KMS-generated key material do."
  },
  "get_status_not_found": {
    "Code": "NotFoundException",
    "Message": "Key 00000000-0000-0000-0000-000000000000 is not found."
  },
  "get_status_pending_deletion_key": {
    "Code": "KMSInvalidStateException",
    "Message": "\u003cKEY_ARN\u003e is pending deletion."
  }
}