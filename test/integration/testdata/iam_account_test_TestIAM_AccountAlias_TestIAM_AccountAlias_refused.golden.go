{
  "double_dash": {
    "Code": "ValidationError",
    "HTTPStatus": 400,
    "Message": "1 validation error detected: Value 'iam--alias' at 'accountAlias' failed to satisfy constraint: Member must satisfy regular expression pattern: ^[a-z0-9]([a-z0-9]|-(?!-)){1,61}[a-z0-9]$"
  },
  "not_the_alias": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "The account alias iam-alias-first cannot be found."
  },
  "same_alias": {
    "Code": "EntityAlreadyExists",
    "HTTPStatus": 409,
    "Message": "The account alias iam-alias-second already exists."
  }
}