{
  "create_duplicate": {
    "Code": "EntityAlreadyExists",
    "HTTPStatus": 409,
    "Message": "Login Profile for User iam-usr-login-user already exists."
  },
  "create_missing_user": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "The user with name iam-usr-login-missing cannot be found."
  },
  "delete_user_with_login_profile": {
    "Code": "DeleteConflict",
    "HTTPStatus": 409,
    "Message": "Cannot delete entity, must delete login profile first."
  },
  "get_missing_user": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "The user with name iam-usr-login-missing cannot be found."
  },
  "update_weak_password": {
    "Code": "PasswordPolicyViolation",
    "HTTPStatus": 400,
    "Message": "Password does not conform to the account password policy."
  }
}