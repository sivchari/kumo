{
  "create_malformed_document": {
    "Code": "MalformedPolicyDocument",
    "HTTPStatus": 400,
    "Message": "Syntax errors in policy."
  },
  "create_missing_policy": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "Policy arn:aws:iam::123456789012:policy/iam-ver/iam-ver-missing does not exist or is not attachable."
  },
  "delete_default_version": {
    "Code": "DeleteConflict",
    "HTTPStatus": 409,
    "Message": "Cannot delete the default version of a policy."
  },
  "delete_missing_policy": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "Policy arn:aws:iam::123456789012:policy/iam-ver/iam-ver-missing was not found."
  },
  "delete_missing_version": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "Policy arn:aws:iam::123456789012:policy/iam-ver/iam-ver-errors version v9 does not exist or is not attachable."
  },
  "get_invalid_version_id": {
    "Code": "ValidationError",
    "HTTPStatus": 400,
    "Message": "1 validation error detected: Value 'one' at 'versionId' failed to satisfy constraint: Member must satisfy regular expression pattern: v[1-9][0-9]*(\\.[A-Za-z0-9-]*)?"
  },
  "get_missing_policy": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "Policy arn:aws:iam::123456789012:policy/iam-ver/iam-ver-missing version v1 does not exist or is not attachable."
  },
  "get_missing_version": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "Policy arn:aws:iam::123456789012:policy/iam-ver/iam-ver-errors version v9 does not exist or is not attachable."
  },
  "list_invalid_marker": {
    "Code": "ValidationError",
    "HTTPStatus": 400,
    "Message": "Invalid Marker."
  },
  "list_missing_policy": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "Policy arn:aws:iam::123456789012:policy/iam-ver/iam-ver-missing does not exist or is not attachable."
  },
  "set_default_missing_policy": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "Policy arn:aws:iam::123456789012:policy/iam-ver/iam-ver-missing was not found."
  },
  "set_default_missing_version": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "Policy arn:aws:iam::123456789012:policy/iam-ver/iam-ver-errors version v9 does not exist or is not attachable."
  }
}