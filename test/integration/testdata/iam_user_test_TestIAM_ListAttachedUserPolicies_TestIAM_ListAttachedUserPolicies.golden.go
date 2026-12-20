{
  "delete_user_with_attached_policy": {
    "Code": "DeleteConflict",
    "HTTPStatus": 409,
    "Message": "Cannot delete entity, must detach all policies first."
  },
  "invalid_path_prefix": {
    "Code": "ValidationError",
    "HTTPStatus": 400,
    "Message": "1 validation error detected: Value 'no-slash' at 'pathPrefix' failed to satisfy constraint: Member must satisfy regular expression pattern: /[!-\\u007F]*"
  },
  "missing_user": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "The user with name iam-usr-attached-missing cannot be found."
  }
}