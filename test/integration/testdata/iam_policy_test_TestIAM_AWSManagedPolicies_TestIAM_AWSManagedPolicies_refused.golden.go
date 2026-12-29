{
  "delete_role_with_policy": {
    "Code": "DeleteConflict",
    "HTTPStatus": 409,
    "Message": "Cannot delete entity, must detach all policies first."
  },
  "get_policy": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "Policy arn:aws:iam::aws:policy/service-role/AWSLambdaBasicExecutionRole does not exist."
  },
  "group_attach_malformed": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "Policy arn:aws:iam::aws:policy/ does not exist or is not attachable."
  },
  "group_detach_again": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "Policy arn:aws:iam::aws:policy/ReadOnlyAccess was not found."
  },
  "role_attach_malformed": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "Policy arn:aws:iam::aws:policy/ does not exist."
  },
  "role_detach_again": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "Policy arn:aws:iam::aws:policy/ReadOnlyAccess is not attached to role iam-awsmanaged-entity."
  },
  "user_attach_malformed": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "Policy arn:aws:iam::aws:policy/ does not exist."
  },
  "user_detach_again": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "Policy arn:aws:iam::aws:policy/ReadOnlyAccess is not attached to user iam-awsmanaged-entity."
  }
}