{
  "access_key_status": {
    "Code": "ValidationError",
    "HTTPStatus": 400,
    "Message": "1 validation error detected: Value 'Disabled' at 'status' failed to satisfy constraint: Member must satisfy enum value set: [Active, Inactive, Expired]"
  },
  "attached_path_prefix": {
    "Code": "ValidationError",
    "HTTPStatus": 400,
    "Message": "1 validation error detected: Value 'no-slash' at 'pathPrefix' failed to satisfy constraint: Member must satisfy regular expression pattern: /[!-\\u007F]*"
  },
  "group_document": {
    "Code": "MalformedPolicyDocument",
    "HTTPStatus": 400,
    "Message": "Syntax errors in policy."
  },
  "group_name": {
    "Code": "ValidationError",
    "HTTPStatus": 400,
    "Message": "1 validation error detected: Value 'bad name!' at 'groupName' failed to satisfy constraint: Member must satisfy regular expression pattern: [\\w+=,.@-]+"
  },
  "group_path": {
    "Code": "ValidationError",
    "HTTPStatus": 400,
    "Message": "1 validation error detected: Value 'no-slash' at 'path' failed to satisfy constraint: Member must satisfy regular expression pattern: (/)|(/[!-\\u007F]+/)"
  },
  "groups_path_prefix": {
    "Code": "ValidationError",
    "HTTPStatus": 400,
    "Message": "1 validation error detected: Value 'no-slash' at 'pathPrefix' failed to satisfy constraint: Member must satisfy regular expression pattern: /[!-\\u007F]*"
  },
  "instance_profiles_path_prefix": {
    "Code": "ValidationError",
    "HTTPStatus": 400,
    "Message": "1 validation error detected: Value 'no-slash' at 'pathPrefix' failed to satisfy constraint: Member must satisfy regular expression pattern: /[!-\\u007F]*"
  },
  "long_group_name": {
    "Code": "ValidationError",
    "HTTPStatus": 400,
    "Message": "1 validation error detected: Value 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa' at 'groupName' failed to satisfy constraint: Member must have length less than or equal to 128"
  },
  "new_path": {
    "Code": "ValidationError",
    "HTTPStatus": 400,
    "Message": "1 validation error detected: Value 'no-slash' at 'newPath' failed to satisfy constraint: Member must satisfy regular expression pattern: (/)|(/[!-\\u007F]+/)"
  },
  "new_user_name": {
    "Code": "ValidationError",
    "HTTPStatus": 400,
    "Message": "1 validation error detected: Value 'bad name!' at 'newUserName' failed to satisfy constraint: Member must satisfy regular expression pattern: [\\w+=,.@-]+"
  },
  "policies_path_prefix": {
    "Code": "ValidationError",
    "HTTPStatus": 400,
    "Message": "1 validation error detected: Value 'no-slash' at 'pathPrefix' failed to satisfy constraint: Member must satisfy regular expression pattern: /[!-\\u007F]*"
  },
  "policy_arn": {
    "Code": "InvalidInput",
    "HTTPStatus": 400,
    "Message": "ARN not-an-arn-at-all-1234 is not valid."
  },
  "policy_name": {
    "Code": "ValidationError",
    "HTTPStatus": 400,
    "Message": "1 validation error detected: Value 'bad name!' at 'policyName' failed to satisfy constraint: Member must satisfy regular expression pattern: [\\w+=,.@-]+"
  },
  "roles_path_prefix": {
    "Code": "ValidationError",
    "HTTPStatus": 400,
    "Message": "1 validation error detected: Value 'no-slash' at 'pathPrefix' failed to satisfy constraint: Member must satisfy regular expression pattern: /[!-\\u007F]*"
  },
  "short_access_key_id": {
    "Code": "ValidationError",
    "HTTPStatus": 400,
    "Message": "1 validation error detected: Value 'short' at 'accessKeyId' failed to satisfy constraint: Member must have length greater than or equal to 16"
  },
  "user_document_array": {
    "Code": "MalformedPolicyDocument",
    "HTTPStatus": 400,
    "Message": "Syntax errors in policy."
  },
  "user_document_no_statement": {
    "Code": "MalformedPolicyDocument",
    "HTTPStatus": 400,
    "Message": "Syntax errors in policy."
  },
  "user_document_not_json": {
    "Code": "MalformedPolicyDocument",
    "HTTPStatus": 400,
    "Message": "Syntax errors in policy."
  },
  "users_path_prefix": {
    "Code": "ValidationError",
    "HTTPStatus": 400,
    "Message": "1 validation error detected: Value 'no-slash' at 'pathPrefix' failed to satisfy constraint: Member must satisfy regular expression pattern: /[!-\\u007F]*"
  },
  "version_document": {
    "Code": "MalformedPolicyDocument",
    "HTTPStatus": 400,
    "Message": "Syntax errors in policy."
  },
  "version_id": {
    "Code": "ValidationError",
    "HTTPStatus": 400,
    "Message": "1 validation error detected: Value 'one' at 'versionId' failed to satisfy constraint: Member must satisfy regular expression pattern: v[1-9][0-9]*(\\.[A-Za-z0-9-]*)?"
  }
}