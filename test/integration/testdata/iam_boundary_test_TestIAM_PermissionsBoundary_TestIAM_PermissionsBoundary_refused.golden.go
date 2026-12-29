{
  "create_user_missing_policy": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "Policy arn:aws:iam::000000000000:policy/iam-boundary-missing does not exist."
  },
  "delete_policy_in_use": {
    "Code": "DeleteConflict",
    "HTTPStatus": 409,
    "Message": "Cannot delete a policy used as a permissions boundary."
  },
  "missing_role": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "The role with name iam-missing cannot be found."
  },
  "role_missing_policy": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "Policy arn:aws:iam::000000000000:policy/iam-boundary-missing does not exist."
  },
  "user_missing_policy": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "Policy arn:aws:iam::000000000000:policy/iam-boundary-missing does not exist."
  }
}