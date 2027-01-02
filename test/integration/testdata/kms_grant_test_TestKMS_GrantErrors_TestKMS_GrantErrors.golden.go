{
  "create_alias": {
    "Code": "InvalidArnException",
    "Message": "Key Aliases are not supported for this operation."
  },
  "create_data_key_on_rsa": {
    "Code": "ValidationException",
    "Message": "Operation GenerateDataKey is not permitted in a grant on \u003cKEY_ARN\u003e, whose KeySpec RSA_2048 is asymmetric."
  },
  "create_data_key_on_signing": {
    "Code": "ValidationException",
    "Message": "Operation GenerateDataKey is not permitted in a grant on \u003cKEY_ARN\u003e, whose KeyUsage is SIGN_VERIFY."
  },
  "create_disabled_key": {
    "Code": "DisabledException",
    "Message": "\u003cKEY_ARN\u003e is disabled."
  },
  "create_dry_run": {
    "Code": "DryRunOperationException",
    "Message": "The request would have succeeded, but the DryRun option is set."
  },
  "create_encrypt_on_signing": {
    "Code": "ValidationException",
    "Message": "Operation Encrypt is not permitted in a grant on \u003cKEY_ARN\u003e, whose KeyUsage is SIGN_VERIFY."
  },
  "create_grantee_not_arn": {
    "Code": "InvalidArnException",
    "Message": "ARN is not valid: someone"
  },
  "create_grantee_with_space": {
    "Code": "ValidationException",
    "Message": "1 validation error detected: Value 'arn:aws:iam::123456789012:role/has space' at 'granteePrincipal' failed to satisfy constraint: Member must satisfy regular expression pattern: ^[\\w+=,.@:/-]+$"
  },
  "create_invalid_name": {
    "Code": "ValidationException",
    "Message": "1 validation error detected: Value 'not valid!' at 'name' failed to satisfy constraint: Member must satisfy regular expression pattern: ^[a-zA-Z0-9:/_-]+$"
  },
  "create_key_not_found": {
    "Code": "NotFoundException",
    "Message": "Key 00000000-0000-0000-0000-000000000000 is not found."
  },
  "create_malformed_arn": {
    "Code": "InvalidArnException",
    "Message": "The specified ARN is not valid: arn:aws:s3:::bucket."
  },
  "create_name_too_long": {
    "Code": "ValidationException",
    "Message": "1 validation error detected: Value 'nnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnn' at 'name' failed to satisfy constraint: Member must have length less than or equal to 256"
  },
  "create_pending_deletion": {
    "Code": "KMSInvalidStateException",
    "Message": "\u003cKEY_ARN\u003e is pending deletion."
  },
  "create_public_key_on_symmetric": {
    "Code": "ValidationException",
    "Message": "Operation GetPublicKey is not permitted in a grant on \u003cKEY_ARN\u003e, whose KeySpec SYMMETRIC_DEFAULT is symmetric."
  },
  "create_retiring_not_arn": {
    "Code": "InvalidArnException",
    "Message": "ARN is not valid: arn:aws:iam::123456789012:group/admins"
  },
  "create_sign_on_symmetric": {
    "Code": "ValidationException",
    "Message": "Operation Sign is not permitted in a grant on \u003cKEY_ARN\u003e, whose KeyUsage is ENCRYPT_DECRYPT."
  },
  "create_too_many_grant_tokens": {
    "Code": "ValidationException",
    "Message": "1 validation error detected: Value '[token, token, token, token, token, token, token, token, token, token, token]' at 'grantTokens' failed to satisfy constraint: Member must have length less than or equal to 10"
  },
  "create_unknown_operation": {
    "Code": "ValidationException",
    "Message": "1 validation error detected: Value '[Teleport]' at 'operations' failed to satisfy constraint: Member must satisfy constraint: [Member must satisfy enum value set: [Decrypt, Encrypt, GenerateDataKey, GenerateDataKeyWithoutPlaintext, ReEncryptFrom, ReEncryptTo, Sign, Verify, GetPublicKey, CreateGrant, RetireGrant, DescribeKey, GenerateDataKeyPair, GenerateDataKeyPairWithoutPlaintext, GenerateMac, VerifyMac, DeriveSharedSecret, Encapsulate, Decapsulate]]"
  },
  "list_alias": {
    "Code": "InvalidArnException",
    "Message": "Key Aliases are not supported for this operation."
  },
  "list_empty_grantee": {
    "Code": "ValidationException",
    "Message": "1 validation error detected: Value '' at 'granteePrincipal' failed to satisfy constraint: Member must have length greater than or equal to 1"
  },
  "list_invalid_grant_id": {
    "Code": "InvalidGrantIdException",
    "Message": "The specified GrantId is not valid: not-a-grant-id."
  },
  "list_invalid_marker": {
    "Code": "InvalidMarkerException",
    "Message": ""
  },
  "list_key_not_found": {
    "Code": "NotFoundException",
    "Message": "Key 00000000-0000-0000-0000-000000000000 is not found."
  },
  "list_limit_above_max": {
    "Code": "ValidationException",
    "Message": "1 validation error detected: Value '1001' at 'limit' failed to satisfy constraint: Member must have value less than or equal to 1000"
  },
  "list_limit_zero": {
    "Code": "ValidationException",
    "Message": "1 validation error detected: Value '0' at 'limit' failed to satisfy constraint: Member must have value greater than or equal to 1"
  },
  "retirable_invalid_marker": {
    "Code": "InvalidMarkerException",
    "Message": ""
  },
  "retirable_not_arn": {
    "Code": "InvalidArnException",
    "Message": "ARN is not valid: someone"
  },
  "retire_dry_run": {
    "Code": "DryRunOperationException",
    "Message": "The request would have succeeded, but the DryRun option is set."
  },
  "retire_grant_not_held": {
    "Code": "AccessDeniedException",
    "Message": "User: \u003cACCOUNT_ARN\u003e is not authorized to perform: kms:RetireGrant on this resource because the resource does not exist in this Region, no resource-based policies allow access, or a resource-based policy explicitly denies access"
  },
  "retire_invalid_grant_id": {
    "Code": "InvalidGrantIdException",
    "Message": "The specified GrantId is not valid: not-a-grant-id."
  },
  "retire_invalid_token": {
    "Code": "InvalidGrantTokenException",
    "Message": "The specified grant token is not valid."
  },
  "retire_key_id_not_arn": {
    "Code": "NotFoundException",
    "Message": "Invalid arn \u003cKEY_ID\u003e"
  },
  "retire_nothing_identified": {
    "Code": "ValidationException",
    "Message": "You must specify either GrantToken, or both GrantId and KeyId, to identify the grant to retire."
  },
  "retire_pending_deletion": {
    "Code": "KMSInvalidStateException",
    "Message": "\u003cKEY_ARN\u003e is pending deletion."
  },
  "retire_token_of_another_grant": {
    "Code": "AccessDeniedException",
    "Message": "User: \u003cACCOUNT_ARN\u003e is not authorized to perform: kms:RetireGrant on this resource because the resource does not exist in this Region, no resource-based policies allow access, or a resource-based policy explicitly denies access"
  },
  "revoke_dry_run": {
    "Code": "DryRunOperationException",
    "Message": "The request would have succeeded, but the DryRun option is set."
  },
  "revoke_invalid_grant_id": {
    "Code": "InvalidGrantIdException",
    "Message": "The specified GrantId is not valid: not-a-grant-id."
  },
  "revoke_key_not_found": {
    "Code": "NotFoundException",
    "Message": "Key 00000000-0000-0000-0000-000000000000 is not found."
  },
  "revoke_missing_grant": {
    "Code": "NotFoundException",
    "Message": "Grant ID 0000000000000000000000000000000000000000000000000000000000000000 not found"
  },
  "revoke_pending_deletion": {
    "Code": "KMSInvalidStateException",
    "Message": "\u003cKEY_ARN\u003e is pending deletion."
  }
}