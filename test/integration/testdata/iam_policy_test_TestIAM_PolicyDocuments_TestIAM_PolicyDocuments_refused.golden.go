{
  "create_policy_not_json": {
    "Code": "MalformedPolicyDocument",
    "HTTPStatus": 400,
    "Message": "Syntax errors in policy."
  },
  "create_policy_statement_not_object": {
    "Code": "MalformedPolicyDocument",
    "HTTPStatus": 400,
    "Message": "Syntax errors in policy."
  },
  "create_policy_too_long": {
    "Code": "LimitExceeded",
    "HTTPStatus": 409,
    "Message": "Cannot exceed quota for PolicySize: 6144"
  },
  "create_policy_trust_document": {
    "Code": "MalformedPolicyDocument",
    "HTTPStatus": 400,
    "Message": "Policy document should not specify a principal."
  },
  "create_role_identity_document": {
    "Code": "MalformedPolicyDocument",
    "HTTPStatus": 400,
    "Message": "Has prohibited field Resource."
  },
  "create_role_not_json": {
    "Code": "MalformedPolicyDocument",
    "HTTPStatus": 400,
    "Message": "Syntax errors in policy."
  },
  "create_role_too_long": {
    "Code": "LimitExceeded",
    "HTTPStatus": 409,
    "Message": "Cannot exceed quota for ACLSizePerRole: 2048"
  },
  "create_version_not_json": {
    "Code": "MalformedPolicyDocument",
    "HTTPStatus": 400,
    "Message": "Syntax errors in policy."
  },
  "create_version_statement_not_object": {
    "Code": "MalformedPolicyDocument",
    "HTTPStatus": 400,
    "Message": "Syntax errors in policy."
  },
  "create_version_too_long": {
    "Code": "LimitExceeded",
    "HTTPStatus": 409,
    "Message": "Cannot exceed quota for PolicySize: 6144"
  },
  "create_version_trust_document": {
    "Code": "MalformedPolicyDocument",
    "HTTPStatus": 400,
    "Message": "Policy document should not specify a principal."
  },
  "put_role_policy_name": {
    "Code": "ValidationError",
    "HTTPStatus": 400,
    "Message": "1 validation error detected: Value 'bad name!' at 'policyName' failed to satisfy constraint: Member must satisfy regular expression pattern: [\\w+=,.@-]+"
  },
  "update_trust_identity_document": {
    "Code": "MalformedPolicyDocument",
    "HTTPStatus": 400,
    "Message": "Has prohibited field Resource."
  },
  "update_trust_not_json": {
    "Code": "MalformedPolicyDocument",
    "HTTPStatus": 400,
    "Message": "Syntax errors in policy."
  },
  "update_trust_too_long": {
    "Code": "LimitExceeded",
    "HTTPStatus": 409,
    "Message": "Cannot exceed quota for ACLSizePerRole: 2048"
  }
}