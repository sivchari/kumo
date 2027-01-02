{
  "missing_policy": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "Policy arn:aws:iam::000000000000:policy/iam-missing does not exist."
  },
  "unknown_entity_filter": {
    "Code": "ValidationError",
    "HTTPStatus": 400,
    "Message": "1 validation error detected: Value 'Robot' at 'entityFilter' failed to satisfy constraint: Member must satisfy enum value set: [User, Role, Group, LocalManagedPolicy, AWSManagedPolicy]"
  },
  "unknown_usage_filter": {
    "Code": "ValidationError",
    "HTTPStatus": 400,
    "Message": "1 validation error detected: Value 'Anything' at 'policyUsageFilter' failed to satisfy constraint: Member must satisfy enum value set: [PermissionsPolicy, PermissionsBoundary]"
  }
}