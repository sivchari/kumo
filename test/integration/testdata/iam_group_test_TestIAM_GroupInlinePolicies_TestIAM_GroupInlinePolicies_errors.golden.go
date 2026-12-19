{
  "delete_group_with_inline_policy": {
    "Code": "DeleteConflict",
    "HTTPStatus": 409,
    "Message": "Cannot delete entity, must delete policies first."
  },
  "delete_missing_policy": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "The group policy with name iam-grp-inline-policy cannot be found."
  },
  "get_missing_group": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "The group with name iam-grp-inline-missing cannot be found."
  },
  "get_missing_policy": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "The group policy with name iam-grp-inline-missing cannot be found."
  },
  "list_missing_group": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "The group with name iam-grp-inline-missing cannot be found."
  },
  "put_malformed_document": {
    "Code": "MalformedPolicyDocument",
    "HTTPStatus": 400,
    "Message": "Syntax errors in policy."
  },
  "put_missing_group": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "The group with name iam-grp-inline-missing cannot be found."
  }
}