{
  "create_duplicate": {
    "Code": "EntityAlreadyExists",
    "HTTPStatus": 409,
    "Message": "A policy called iam-managed-a already exists. Duplicate names are not allowed."
  },
  "delete_attached_policy": {
    "Code": "DeleteConflict",
    "HTTPStatus": 409,
    "Message": "Cannot delete a policy attached to entities."
  },
  "delete_deleted": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "Policy arn:aws:iam::000000000000:policy/iam-managed/iam-managed-a does not exist."
  },
  "get_deleted": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "Policy arn:aws:iam::000000000000:policy/iam-managed/iam-managed-a does not exist."
  },
  "group_attach_missing_policy": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "Policy arn:aws:iam::000000000000:policy/iam-missing does not exist or is not attachable."
  },
  "group_delete_while_attached": {
    "Code": "DeleteConflict",
    "HTTPStatus": 409,
    "Message": "Cannot delete entity, must detach all policies first."
  },
  "group_detach_twice": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "Policy arn:aws:iam::000000000000:policy/iam-managed/iam-managed-a was not found."
  },
  "role_attach_missing_policy": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "Policy arn:aws:iam::000000000000:policy/iam-missing does not exist."
  },
  "role_delete_while_attached": {
    "Code": "DeleteConflict",
    "HTTPStatus": 409,
    "Message": "Cannot delete entity, must detach all policies first."
  },
  "role_detach_twice": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "Policy arn:aws:iam::000000000000:policy/iam-managed/iam-managed-a is not attached to role iam-managed-entity."
  },
  "unknown_scope": {
    "Code": "ValidationError",
    "HTTPStatus": 400,
    "Message": "1 validation error detected: Value 'Customer' at 'scope' failed to satisfy constraint: Member must satisfy enum value set: [All, AWS, Local]"
  },
  "user_attach_missing_policy": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "Policy arn:aws:iam::000000000000:policy/iam-missing does not exist."
  },
  "user_delete_while_attached": {
    "Code": "DeleteConflict",
    "HTTPStatus": 409,
    "Message": "Cannot delete entity, must detach all policies first."
  },
  "user_detach_twice": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "Policy arn:aws:iam::000000000000:policy/iam-managed/iam-managed-a is not attached to user iam-managed-entity."
  }
}