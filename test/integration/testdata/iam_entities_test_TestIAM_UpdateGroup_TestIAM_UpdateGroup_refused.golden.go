{
  "bad_name": {
    "Code": "ValidationError",
    "HTTPStatus": 400,
    "Message": "1 validation error detected: Value 'bad name!' at 'newGroupName' failed to satisfy constraint: Member must satisfy regular expression pattern: [\\w+=,.@-]+"
  },
  "missing_group": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "The group with name iam-update-group-old cannot be found."
  },
  "old_name": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "The group with name iam-update-group-old cannot be found."
  },
  "onto_another_group": {
    "Code": "EntityAlreadyExists",
    "HTTPStatus": 409,
    "Message": "Group with name IAM-UPDATE-GROUP-OTHER already exists."
  }
}