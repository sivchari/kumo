{
  "create_duplicate": {
    "Code": "EntityAlreadyExists",
    "HTTPStatus": 409,
    "Message": "User with name iam-user-old already exists."
  },
  "delete_deleted": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "The user with name iam-user-new cannot be found."
  },
  "delete_with_access_key": {
    "Code": "DeleteConflict",
    "HTTPStatus": 409,
    "Message": "Cannot delete entity, must delete access keys first."
  },
  "delete_with_attached_policy": {
    "Code": "DeleteConflict",
    "HTTPStatus": 409,
    "Message": "Cannot delete entity, must detach all policies first."
  },
  "delete_with_group": {
    "Code": "DeleteConflict",
    "HTTPStatus": 409,
    "Message": "Cannot delete entity, must remove users from group first."
  },
  "delete_with_inline_policy": {
    "Code": "DeleteConflict",
    "HTTPStatus": 409,
    "Message": "Cannot delete entity, must delete policies first."
  },
  "delete_with_login_profile": {
    "Code": "DeleteConflict",
    "HTTPStatus": 409,
    "Message": "Cannot delete entity, must delete login profile first."
  },
  "get_deleted": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "The user with name iam-user-new cannot be found."
  },
  "get_old_name": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "The user with name iam-user-old cannot be found."
  },
  "rename_missing_user": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "The user with name iam-missing cannot be found."
  },
  "rename_onto_existing_user": {
    "Code": "EntityAlreadyExists",
    "HTTPStatus": 409,
    "Message": "User with name iam-user-other already exists."
  }
}