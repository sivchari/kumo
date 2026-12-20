{
  "delete_missing_policy": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "The user policy with name missing cannot be found."
  },
  "delete_user_with_inline_policies": {
    "Code": "DeleteConflict",
    "HTTPStatus": 409,
    "Message": "Cannot delete entity, must delete policies first."
  },
  "get_missing_policy": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "The user policy with name missing cannot be found."
  },
  "get_missing_user": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "The user with name iam-usr-inline-missing cannot be found."
  },
  "list_invalid_marker": {
    "Code": "ValidationError",
    "HTTPStatus": 400,
    "Message": "Invalid Marker."
  },
  "list_missing_user": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "The user with name iam-usr-inline-missing cannot be found."
  },
  "put_invalid_policy_name": {
    "Code": "ValidationError",
    "HTTPStatus": 400,
    "Message": "1 validation error detected: Value 'bad name!' at 'policyName' failed to satisfy constraint: Member must satisfy regular expression pattern: [\\w+=,.@-]+"
  },
  "put_malformed_document": {
    "Code": "MalformedPolicyDocument",
    "HTTPStatus": 400,
    "Message": "Syntax errors in policy."
  },
  "put_missing_user": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "The user with name iam-usr-inline-missing cannot be found."
  }
}