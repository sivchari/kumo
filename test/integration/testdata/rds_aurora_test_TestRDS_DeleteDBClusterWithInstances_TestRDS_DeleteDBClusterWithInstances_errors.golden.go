{
  "instance": {
    "Code": "DBInstanceNotFound",
    "HTTPStatus": 404,
    "Message": "DB instance not found: test-aurora-cascade-instance"
  },
  "not_aurora": {
    "Code": "InvalidParameterCombination",
    "HTTPStatus": 400,
    "Message": "DeleteDBInstances is only valid for Aurora DB clusters."
  },
  "protected": {
    "Code": "InvalidParameterCombination",
    "HTTPStatus": 400,
    "Message": "Cannot delete protected Cluster, please disable deletion protection and try again."
  }
}