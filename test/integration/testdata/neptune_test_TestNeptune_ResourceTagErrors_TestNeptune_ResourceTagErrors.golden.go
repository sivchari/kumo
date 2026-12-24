{
  "add_empty_key": {
    "Code": "InvalidParameterValue",
    "HTTPStatus": 400,
    "Message": "Tag keys must not be empty."
  },
  "add_missing_cluster": {
    "Code": "DBClusterNotFoundFault",
    "HTTPStatus": 404,
    "Message": "DB cluster not found: test-neptune-tags-missing"
  },
  "add_no_tags": {
    "Code": "MissingParameter",
    "HTTPStatus": 400,
    "Message": "The request must contain the parameter Tags"
  },
  "list_missing_cluster": {
    "Code": "DBClusterNotFoundFault",
    "HTTPStatus": 404,
    "Message": "DB cluster not found: test-neptune-tags-missing"
  },
  "list_missing_instance": {
    "Code": "DBInstanceNotFound",
    "HTTPStatus": 404,
    "Message": "DB instance not found: test-neptune-tags-missing"
  },
  "list_not_rds_arn": {
    "Code": "InvalidParameterValue",
    "HTTPStatus": 400,
    "Message": "Invalid resource name: arn:aws:neptune:us-east-1:000000000000:cluster:test-neptune-tags-missing"
  },
  "list_other_type": {
    "Code": "InvalidParameterValue",
    "HTTPStatus": 400,
    "Message": "Unsupported resource type 'og' in resource name: arn:aws:rds:us-east-1:000000000000:og:test-neptune-tags-missing"
  },
  "remove_missing": {
    "Code": "DBClusterNotFoundFault",
    "HTTPStatus": 404,
    "Message": "DB cluster not found: test-neptune-tags-missing"
  },
  "remove_no_keys": {
    "Code": "MissingParameter",
    "HTTPStatus": 400,
    "Message": "The request must contain the parameter TagKeys"
  }
}