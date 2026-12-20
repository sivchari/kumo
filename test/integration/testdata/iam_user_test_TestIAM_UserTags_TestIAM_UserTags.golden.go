{
  "list_missing_user": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "The user with name iam-usr-tags-missing cannot be found."
  },
  "tag_duplicate_keys": {
    "Code": "InvalidInput",
    "HTTPStatus": 400,
    "Message": "Duplicate tag keys found. Please note that Tag keys are case insensitive."
  },
  "tag_invalid_key": {
    "Code": "ValidationError",
    "HTTPStatus": 400,
    "Message": "1 validation error detected: Value 'bad#key' at 'tags.1.member.key' failed to satisfy constraint: Member must satisfy regular expression pattern: [\\p{L}\\p{Z}\\p{N}_.:/=+\\-@]+"
  },
  "tag_missing_user": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "The user with name iam-usr-tags-missing cannot be found."
  },
  "untag_missing_user": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "The user with name iam-usr-tags-missing cannot be found."
  }
}