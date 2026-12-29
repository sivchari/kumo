{
  "add_missing_role": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "The role with name iam-missing cannot be found."
  },
  "add_second_role": {
    "Code": "LimitExceeded",
    "HTTPStatus": 409,
    "Message": "Instance profile iam-profile-b already has a role attached."
  },
  "create_duplicate": {
    "Code": "EntityAlreadyExists",
    "HTTPStatus": 409,
    "Message": "Instance profile with name iam-profile-b already exists."
  },
  "delete_with_role": {
    "Code": "DeleteConflict",
    "HTTPStatus": 409,
    "Message": "Cannot delete instance profile iam-profile-b; remove roles first."
  },
  "get_deleted": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "Instance profile iam-profile-b does not exist."
  },
  "list_for_missing_role": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "The role with name iam-missing cannot be found."
  },
  "remove_role_it_does_not_hold": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "Role iam-profile-spare-role is not attached to instance profile iam-profile-b."
  }
}