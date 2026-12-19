{
  "add_missing_group": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "The group with name iam-grp-err-missing cannot be found."
  },
  "add_missing_user": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "The user with name iam-grp-err-no-user cannot be found."
  },
  "create_duplicate": {
    "Code": "EntityAlreadyExists",
    "HTTPStatus": 409,
    "Message": "Group with name iam-grp-err-group already exists."
  },
  "create_duplicate_other_case": {
    "Code": "EntityAlreadyExists",
    "HTTPStatus": 409,
    "Message": "Group with name IAM-GRP-ERR-GROUP already exists."
  },
  "create_invalid_name": {
    "Code": "ValidationError",
    "HTTPStatus": 400,
    "Message": "1 validation error detected: Value 'bad name!' at 'groupName' failed to satisfy constraint: Member must satisfy regular expression pattern: [\\w+=,.@-]+"
  },
  "create_invalid_path": {
    "Code": "ValidationError",
    "HTTPStatus": 400,
    "Message": "1 validation error detected: Value 'no-slashes' at 'path' failed to satisfy constraint: Member must satisfy regular expression pattern: (/)|(/[!-\\u007F]+/)"
  },
  "delete_missing": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "The group with name iam-grp-err-missing cannot be found."
  },
  "delete_user_in_group": {
    "Code": "DeleteConflict",
    "HTTPStatus": 409,
    "Message": "Cannot delete entity, must remove users from group first."
  },
  "delete_with_user": {
    "Code": "DeleteConflict",
    "HTTPStatus": 409,
    "Message": "Cannot delete entity, must remove users from group first."
  },
  "get_missing": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "The group with name iam-grp-err-missing cannot be found."
  },
  "list_for_missing_user": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "The user with name iam-grp-err-no-user cannot be found."
  },
  "list_invalid_marker": {
    "Code": "ValidationError",
    "HTTPStatus": 400,
    "Message": "Invalid Marker."
  },
  "list_invalid_path_prefix": {
    "Code": "ValidationError",
    "HTTPStatus": 400,
    "Message": "1 validation error detected: Value 'no-slash' at 'pathPrefix' failed to satisfy constraint: Member must satisfy regular expression pattern: /[!-\\u007F]*"
  },
  "list_max_items_too_large": {
    "Code": "ValidationError",
    "HTTPStatus": 400,
    "Message": "1 validation error detected: Value '1001' at 'maxItems' failed to satisfy constraint: Member must have value less than or equal to 1000"
  },
  "remove_missing_group": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "The group with name iam-grp-err-missing cannot be found."
  },
  "remove_missing_user": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "The user with name iam-grp-err-no-user cannot be found."
  }
}