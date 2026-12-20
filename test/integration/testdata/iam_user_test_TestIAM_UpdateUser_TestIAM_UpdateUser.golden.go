{
  "invalid_new_name": {
    "Code": "ValidationError",
    "HTTPStatus": 400,
    "Message": "1 validation error detected: Value 'bad name!' at 'newUserName' failed to satisfy constraint: Member must satisfy regular expression pattern: [\\w+=,.@-]+"
  },
  "invalid_new_path": {
    "Code": "ValidationError",
    "HTTPStatus": 400,
    "Message": "1 validation error detected: Value 'no-slashes' at 'newPath' failed to satisfy constraint: Member must satisfy regular expression pattern: (/)|(/[!-\\u007F]+/)"
  },
  "rename_missing_user": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "The user with name iam-usr-update-missing cannot be found."
  },
  "rename_onto_existing_user": {
    "Code": "EntityAlreadyExists",
    "HTTPStatus": 409,
    "Message": "User with name iam-usr-update-other already exists."
  }
}