{
  "last_used_unknown_key": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "The Access Key with id AKIAUNKNOWNKEY000000 cannot be found."
  },
  "update_missing_user": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "The user with name iam-usr-key-missing cannot be found."
  },
  "update_short_key_id": {
    "Code": "ValidationError",
    "HTTPStatus": 400,
    "Message": "1 validation error detected: Value 'short' at 'accessKeyId' failed to satisfy constraint: Member must have length greater than or equal to 16"
  },
  "update_status_expired": {
    "Code": "ValidationError",
    "HTTPStatus": 400,
    "Message": "1 validation error detected: Value 'Expired' at 'status' failed to satisfy constraint: Member must satisfy enum value set: [Active, Inactive]"
  },
  "update_unknown_key": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "The Access Key with id AKIAUNKNOWNKEY000000 cannot be found."
  }
}