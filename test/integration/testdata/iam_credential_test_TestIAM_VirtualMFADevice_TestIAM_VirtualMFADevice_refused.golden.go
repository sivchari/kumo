{
  "already_assigned": {
    "Code": "EntityAlreadyExists",
    "HTTPStatus": 409,
    "Message": "The MFA device is already assigned to a user."
  },
  "code_too_short": {
    "Code": "ValidationError",
    "HTTPStatus": 400,
    "Message": "1 validation error detected: Value '123' at 'authenticationCode1' failed to satisfy constraint: Member must satisfy regular expression pattern: [\\d]{6}"
  },
  "deactivate_unassigned": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "MFA Device with serial number arn:aws:iam::000000000000:mfa/iam-mfa/iam-mfa-device cannot be found."
  },
  "delete_assigned": {
    "Code": "DeleteConflict",
    "HTTPStatus": 409,
    "Message": "Cannot delete entity, must deactivate the MFA device first."
  },
  "same_name": {
    "Code": "EntityAlreadyExists",
    "HTTPStatus": 409,
    "Message": "MFADevice entity at the same path and name already exists."
  }
}