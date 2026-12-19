{
  "attach_invalid_arn": {
    "Code": "InvalidInput",
    "HTTPStatus": 400,
    "Message": "ARN not-an-arn-at-all-1234 is not valid."
  },
  "attach_missing_policy": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "Policy arn:aws:iam::123456789012:policy/iam-grp-managed-missing does not exist or is not attachable."
  },
  "attach_to_missing_group": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "The group with name iam-grp-managed-missing cannot be found."
  },
  "delete_group_with_attached_policy": {
    "Code": "DeleteConflict",
    "HTTPStatus": 409,
    "Message": "Cannot delete entity, must detach all policies first."
  },
  "delete_policy_attached_to_group": {
    "Code": "DeleteConflict",
    "HTTPStatus": 409,
    "Message": "Cannot delete a policy attached to entities."
  },
  "detach_not_attached": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "Policy arn:aws:iam::000000000000:policy/iam-grp-managed/iam-grp-managed-policy was not found."
  },
  "list_attached_missing_group": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "The group with name iam-grp-managed-missing cannot be found."
  }
}