{
  "create_for_missing_policy": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "Policy arn:aws:iam::000000000000:policy/iam-missing does not exist or is not attachable."
  },
  "delete_default": {
    "Code": "DeleteConflict",
    "HTTPStatus": 409,
    "Message": "Cannot delete the default version of a policy."
  },
  "delete_missing_version": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "Policy arn:aws:iam::000000000000:policy/iam-versions/iam-versions version v99 does not exist or is not attachable."
  },
  "delete_of_missing_policy": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "Policy arn:aws:iam::000000000000:policy/iam-missing was not found."
  },
  "delete_policy_with_versions": {
    "Code": "DeleteConflict",
    "HTTPStatus": 409,
    "Message": "This policy has more than one version. Before you delete a policy, you must delete the policy's versions. The default version is deleted with the policy."
  },
  "get_missing_version": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "Policy arn:aws:iam::000000000000:policy/iam-versions/iam-versions version v99 does not exist or is not attachable."
  },
  "get_of_missing_policy": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "Policy arn:aws:iam::000000000000:policy/iam-missing version v99 does not exist or is not attachable."
  },
  "list_of_missing_policy": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "Policy arn:aws:iam::000000000000:policy/iam-missing does not exist or is not attachable."
  },
  "set_default_missing_version": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "Policy arn:aws:iam::000000000000:policy/iam-versions/iam-versions version v99 does not exist or is not attachable."
  },
  "set_default_of_missing_policy": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "Policy arn:aws:iam::000000000000:policy/iam-missing was not found."
  },
  "sixth_version": {
    "Code": "LimitExceeded",
    "HTTPStatus": 409,
    "Message": "A managed policy can have up to 5 versions. Before you create a new version, you must delete an existing version."
  }
}