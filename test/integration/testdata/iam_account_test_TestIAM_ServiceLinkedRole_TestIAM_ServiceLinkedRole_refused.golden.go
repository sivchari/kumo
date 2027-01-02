{
  "attach_policy": {
    "Code": "UnmodifiableEntity",
    "HTTPStatus": 400,
    "Message": "Cannot perform the operation on the service-linked role AWSServiceRoleForECS: only ecs.amazonaws.com can modify or delete it."
  },
  "delete_role": {
    "Code": "UnmodifiableEntity",
    "HTTPStatus": 400,
    "Message": "Cannot perform the operation on the service-linked role AWSServiceRoleForECS: only ecs.amazonaws.com can modify or delete it."
  },
  "deleted_role": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "The role with name AWSServiceRoleForECS cannot be found."
  },
  "not_a_service": {
    "Code": "InvalidInput",
    "HTTPStatus": 400,
    "Message": "ecs.example.com is not a valid service name."
  },
  "not_service_linked": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "The service-linked role iam-slr-plain cannot be found."
  },
  "put_policy": {
    "Code": "UnmodifiableEntity",
    "HTTPStatus": 400,
    "Message": "Cannot perform the operation on the service-linked role AWSServiceRoleForECS: only ecs.amazonaws.com can modify or delete it."
  },
  "taken": {
    "Code": "InvalidInput",
    "HTTPStatus": 400,
    "Message": "Service role name AWSServiceRoleForECS has been taken in this account, please try a different suffix."
  },
  "unknown_task": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "Deletion task task/aws-service-role/ecs.amazonaws.com/AWSServiceRoleForECS/missing cannot be found."
  },
  "update_trust": {
    "Code": "UnmodifiableEntity",
    "HTTPStatus": 400,
    "Message": "Cannot perform the operation on the service-linked role AWSServiceRoleForECS: only ecs.amazonaws.com can modify or delete it."
  }
}